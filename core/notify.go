package core

import (
	"errors"
	"os/exec"
	"strings"
	"time"
)

// NotifyCommand, in barnard.toml, is a program Barnard runs for every event,
// as Barnard's own NotifyCommand: for example
//
//	NotifyCommand = 'C:\Tools\notify.exe "%event" "%who" "%what"'
//
// Barnard for Windows never hands the command to a shell (cmd.exe or
// PowerShell). The template is split into the program and its arguments
// first, and only then are %event, %who and %what put in, each as one whole
// argument. A chat message is therefore never read as a command, whatever
// it contains. (Sona's barnard-notify.patch fixes the same danger in the
// terminal Barnard.)

const notifyQueue = 32

func startNotifyRunner(template string) chan []string {
	events := make(chan []string, notifyQueue)
	template = strings.TrimSpace(template)
	go func() {
		for event := range events {
			if template == "" {
				continue
			}
			args, err := NotifyArgs(template, event)
			if err != nil || len(args) == 0 || runsThroughShell(args[0]) {
				continue
			}
			cmd := exec.Command(args[0], args[1:]...)
			hideWindow(cmd)
			if err := cmd.Start(); err != nil {
				continue
			}
			done := make(chan struct{})
			go func() { _ = cmd.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		}
	}()
	return events
}

// runsThroughShell is true for batch files: Windows starts them with cmd.exe,
// which would read the arguments as commands again. They are not run.
func runsThroughShell(program string) bool {
	p := strings.ToLower(strings.TrimSpace(program))
	for _, ext := range []string{".bat", ".cmd"} {
		if strings.HasSuffix(p, ext) {
			return true
		}
	}
	base := p[strings.LastIndexAny(p, `\/`)+1:]
	for _, shell := range []string{"cmd", "cmd.exe", "powershell", "powershell.exe", "pwsh", "pwsh.exe", "sh", "bash", "wscript.exe", "cscript.exe"} {
		if base == shell {
			return true
		}
	}
	return false
}

// SplitCommandLine splits a command template into words. Double or single
// quotes keep spaces inside a word; there are no other special characters.
func SplitCommandLine(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			inWord = true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote is not closed")
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, nil
}

// NotifyArgs builds the program and arguments for one event. The text of the
// event replaces the placeholders after splitting and in one pass, so text
// from one field cannot add arguments or expand another placeholder.
func NotifyArgs(template string, event []string) ([]string, error) {
	for len(event) < 3 {
		event = append(event, "")
	}
	words, err := SplitCommandLine(template)
	if err != nil {
		return nil, err
	}
	r := strings.NewReplacer("%event", event[0], "%who", event[1], "%what", event[2])
	for i, w := range words {
		if i == 0 {
			continue // the program itself is never taken from event text
		}
		words[i] = r.Replace(w)
	}
	return words, nil
}
