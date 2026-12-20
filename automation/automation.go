// Package automation runs a small script of steps against Barnard, for
// tests: the Windows window (Barnard.exe -script FILE) and the headless test
// client use it, so a test can drive the real program without a person.
//
// One step per line; # starts a comment:
//
//	connect NAME-OR-HOST:PORT   connect, and wait until connected
//	join CHANNEL                join a channel, and wait until in it
//	say TEXT                    send a chat message to the channel
//	pm PERSON TEXT              send a private message
//	wait TEXT [SECONDS]         wait until a history line contains TEXT
//	play FILE                   send a sound file
//	stopfile                    stop it
//	talk on|off                 microphone on or off
//	record                      start or stop recording
//	sleep SECONDS
//	check NAME                  a program-specific check (the window: "names")
//	quit
package automation

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Target is the program the script drives. Each call may come from the
// script's own goroutine.
type Target interface {
	Connect(name string) error
	Join(channel string) error
	Say(text string) error
	PM(person, text string) error
	Play(file string) error
	StopFile() error
	Talk(on bool) error
	Record() error
	Check(name string) error
	Quit()
}

// Log collects history lines so a script can wait for them, and writes
// each one to a file.
// Admin is a Target that can also run "admin" steps: passwords, roles and
// permissions (see barnard-headless).
type Admin interface {
	Admin(arg string) error
}

type Log struct {
	mu    sync.Mutex
	lines []string
	out   io.Writer
	cond  *sync.Cond

	lastStep string
}

func NewLog(out io.Writer) *Log {
	l := &Log{out: out}
	l.cond = sync.NewCond(&l.mu)
	return l
}

// Add records a line. kind is "line", "speak" or "step".
func (l *Log) Add(kind, text string) {
	l.mu.Lock()
	if kind == "step" || kind == "fail" {
		l.lastStep = text
		// The script's own steps are not history: a wait must not find
		// its own text.
		text = "\x00"
	}
	l.lines = append(l.lines, text)
	if l.out != nil {
		shown := text
		if shown == "\x00" {
			shown = l.lastStep
		}
		fmt.Fprintf(l.out, "%s %s %s\n", time.Now().Format("15:04:05.000"), kind, shown)
		if f, ok := l.out.(*os.File); ok {
			f.Sync()
		}
	}
	l.cond.Broadcast()
	l.mu.Unlock()
}

// Wait waits until a line added after line number from contains text.
func (l *Log) Wait(text string, from int, timeout time.Duration) (int, bool) {
	deadline := time.Now().Add(timeout)
	timer := time.AfterFunc(timeout, func() {
		l.mu.Lock()
		l.cond.Broadcast()
		l.mu.Unlock()
	})
	defer timer.Stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	for {
		for i := from; i < len(l.lines); i++ {
			if strings.Contains(l.lines[i], text) {
				return i + 1, true
			}
		}
		if time.Now().After(deadline) {
			return len(l.lines), false
		}
		l.cond.Wait()
	}
}

// Len is the number of lines so far.
func (l *Log) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.lines)
}

// Run runs the script. It returns the first failed step as an error.
func Run(script io.Reader, t Target, log *Log) error {
	sc := bufio.NewScanner(script)
	n := 0
	// "wait" looks only at lines after the step before it began, so that a
	// line seen by an earlier wait is not taken again.
	mark := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		cmd, arg, _ := strings.Cut(line, " ")
		arg = strings.TrimSpace(arg)
		log.Add("step", line)
		before := log.Len()
		var err error
		switch strings.ToLower(cmd) {
		case "connect":
			err = t.Connect(arg)
		case "join":
			err = t.Join(arg)
		case "say":
			err = t.Say(arg)
		case "pm":
			person, text, _ := strings.Cut(arg, " ")
			err = t.PM(person, text)
		case "wait":
			text := arg
			seconds := 20.0
			if i := strings.LastIndex(arg, " "); i > 0 {
				if s, perr := strconv.ParseFloat(arg[i+1:], 64); perr == nil {
					text, seconds = arg[:i], s
				}
			}
			var ok bool
			mark, ok = log.Wait(text, mark, time.Duration(seconds*float64(time.Second)))
			if !ok {
				err = fmt.Errorf("did not see %q within %v seconds", text, seconds)
			}
			before = mark
		case "play":
			err = t.Play(arg)
		case "stopfile":
			err = t.StopFile()
		case "talk":
			err = t.Talk(arg != "off")
		case "record":
			err = t.Record()
		case "sleep":
			s, perr := strconv.ParseFloat(arg, 64)
			if perr != nil {
				err = perr
			} else {
				time.Sleep(time.Duration(s * float64(time.Second)))
			}
		case "check":
			err = t.Check(arg)
		case "admin":
			// Channel and people administration (core/admin.go).
			if a, ok := t.(Admin); ok {
				err = a.Admin(arg)
			} else {
				err = fmt.Errorf("this program has no admin steps")
			}
		case "quit":
			log.Add("step", "script finished")
			t.Quit()
			return nil
		default:
			err = fmt.Errorf("unknown step %q", cmd)
		}
		if err != nil {
			log.Add("fail", fmt.Sprintf("line %d: %s: %v", n, line, err))
			return fmt.Errorf("line %d: %s: %w", n, line, err)
		}
		if strings.ToLower(cmd) != "wait" {
			mark = before
		}
	}
	return sc.Err()
}

// AddQuiet records a history line for waits without writing it out (for a
// program that writes its history to the same file itself).
func (l *Log) AddQuiet(text string) {
	l.mu.Lock()
	l.lines = append(l.lines, text)
	l.cond.Broadcast()
	l.mu.Unlock()
}
