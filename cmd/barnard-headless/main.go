// barnard-headless is Barnard's core without a window, for tests: it runs an
// automation script (see package automation) and writes every history line
// to a log. It uses exactly the code the Windows window uses for the
// connection, the sound and stereo, so the same test can run on Linux and,
// as barnard-headless.exe, under Wine.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.stormux.org/storm/barnard/automation"
	"git.stormux.org/storm/barnard/core"
	"git.stormux.org/storm/barnard/gumble/go-openal/openal"
	_ "git.stormux.org/storm/barnard/gumble/opus"
	"git.stormux.org/storm/barnard/settings"
)

type ui struct {
	log *automation.Log
	// Answers for channel password questions, from "admin answer" steps.
	mu      sync.Mutex
	answers []string
}

// AskChannelPassword answers with the next "admin answer", or cancels.
func (u *ui) AskChannelPassword(channel string, wrong bool, answer func(string)) {
	if wrong {
		u.log.Add("line", "password question: wrong, asked again for "+channel)
	} else {
		u.log.Add("line", "password question for "+channel)
	}
	u.mu.Lock()
	next := ""
	if len(u.answers) > 0 {
		next, u.answers = u.answers[0], u.answers[1:]
	}
	u.mu.Unlock()
	go answer(next)
}

func (u *ui) Line(text string, speak bool) {
	kind := "line"
	if speak {
		kind = "speak"
	}
	u.log.Add(kind, text)
}
func (u *ui) Changed() {}

type target struct {
	c     *core.Core
	s     *settings.Settings
	log   *automation.Log
	ui    *ui
	trust bool
	quit  chan struct{}
}

func (t *target) Connect(name string) error {
	server := settings.SavedServer{Name: name}
	found := false
	for _, s := range t.s.Snapshot().SavedServers {
		if strings.EqualFold(s.Name, name) {
			server, found = s, true
		}
	}
	if !found {
		host, port := name, 64738
		if i := strings.LastIndex(name, ":"); i > 0 {
			fmt.Sscanf(name[i+1:], "%d", &port)
			host = name[:i]
		}
		server = settings.SavedServer{Name: name, Host: host, Port: port}
	}
	for attempt := 0; attempt < 2; attempt++ {
		done := make(chan error, 1)
		t.c.Connect(server, func(err error) { done <- err })
		err := <-done
		var untrusted *core.UntrustedCertificateError
		if errors.As(err, &untrusted) && t.trust {
			t.log.Add("line", "Trusting the test server's own certificate "+untrusted.Fingerprint)
			server.Fingerprint = untrusted.Fingerprint
			continue
		}
		return err
	}
	return errors.New("could not connect")
}

func (t *target) Join(channel string) error {
	if !t.c.JoinByName(channel) {
		return fmt.Errorf("no channel %q", channel)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if id, ok := t.c.SelfChannel(); ok {
			if tree := t.c.Tree(); tree != nil && nodeName(tree, id) == channel {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("did not get into %q", channel)
}

func nodeName(n *core.Node, id uint32) string {
	if !n.IsUser && n.ID == id {
		return n.Name
	}
	for _, c := range n.Children {
		if name := nodeName(c, id); name != "" {
			return name
		}
	}
	return ""
}

func (t *target) Say(text string) error {
	if !t.c.SendChat(text) {
		return errors.New("not sent")
	}
	return nil
}

func (t *target) PM(person, text string) error {
	session, ok := t.c.UserByName(person)
	if !ok {
		return fmt.Errorf("no one called %q", person)
	}
	t.c.SendPrivate(session, text)
	return nil
}

func (t *target) Play(file string) error { t.c.PlayFile(file); return nil }
func (t *target) StopFile() error        { t.c.StopFile(); return nil }
func (t *target) Talk(on bool) error     { t.c.SetTalking(on); return nil }
func (t *target) Record() error          { t.c.ToggleRecording(); return nil }
func (t *target) Check(name string) error {
	switch name {
	case "status":
		t.log.Add("line", "Status: "+t.c.Status())
		return nil
	case "sounds":
		// Plays every event sound once, on the event sound device.
		t.c.Sounds.Configure("", 1, true)
		for _, ev := range []string{"connect", "join", "leave", "msg", "pm", "micup", "micdown", "disconnect"} {
			t.c.Sounds.Play(ev, "")
			t.log.Add("line", "Played the sound for "+ev)
			time.Sleep(2500 * time.Millisecond)
		}
		return nil
	}
	return fmt.Errorf("unknown check %q", name)
}
func (t *target) Quit() { close(t.quit) }

// Admin runs an "admin" step:
//
//	admin answer PASSWORD            the next password question's answer
//	admin password CHANNEL PASSWORD  admin remove-password CHANNEL
//	admin info CHANNEL               admin position CHANNEL NUMBER
//	admin link CHANNEL               admin unlink CHANNEL
//	admin register PERSON            admin roles PERSON
//	admin server-admin PERSON on|off admin channel-admin PERSON on|off
//	admin allow|deny|default PERSON NUMBER (a permission, from 0)
//	admin list-admins
func (t *target) Admin(arg string) error {
	f := strings.Fields(arg)
	if len(f) == 0 {
		return errors.New("admin what?")
	}
	channel := func(name string) (uint32, error) {
		if id, ok := t.c.ChannelByName(name); ok {
			return id, nil
		}
		return 0, fmt.Errorf("no channel %q", name)
	}
	person := func(name string) (uint32, error) {
		if s, ok := t.c.UserByName(name); ok {
			return s, nil
		}
		return 0, fmt.Errorf("no person %q", name)
	}
	need := func(n int) error {
		if len(f) < n {
			return fmt.Errorf("admin %s needs %d words", f[0], n-1)
		}
		return nil
	}
	switch f[0] {
	case "answer":
		if err := need(2); err != nil {
			return err
		}
		t.ui.mu.Lock()
		t.ui.answers = append(t.ui.answers, f[1])
		t.ui.mu.Unlock()
		return nil
	case "list-admins":
		t.c.ListServerAdmins()
		return nil
	}
	if err := need(2); err != nil {
		return err
	}
	switch f[0] {
	case "password", "remove-password", "info", "position", "link", "unlink":
		id, err := channel(f[1])
		if err != nil {
			return err
		}
		switch f[0] {
		case "password":
			if err := need(3); err != nil {
				return err
			}
			t.c.SetChannelPassword(id, f[2])
		case "remove-password":
			t.c.SetChannelPassword(id, "")
		case "info":
			t.c.ChannelInfo(id)
		case "position":
			if err := need(3); err != nil {
				return err
			}
			n, err := strconv.Atoi(f[2])
			if err != nil {
				return err
			}
			t.c.SetChannelPosition(id, int32(n))
		case "link":
			t.c.SetLinked(id, true)
		case "unlink":
			t.c.SetLinked(id, false)
		}
		return nil
	}
	s, err := person(f[1])
	if err != nil {
		return err
	}
	switch f[0] {
	case "register":
		t.c.Register(s)
	case "roles":
		t.c.SayPerson(s)
	case "server-admin", "channel-admin":
		if err := need(3); err != nil {
			return err
		}
		if f[0] == "server-admin" {
			t.c.SetServerAdmin(s, f[2] == "on")
		} else {
			t.c.SetChannelAdmin(s, f[2] == "on")
		}
	case "allow", "deny", "default":
		if err := need(3); err != nil {
			return err
		}
		n, err := strconv.Atoi(f[2])
		if err != nil {
			return err
		}
		t.c.SetPermission(s, n, f[0])
	default:
		return fmt.Errorf("unknown admin step %q", f[0])
	}
	return nil
}

func main() {
	script := flag.String("script", "", "automation script to run")
	logPath := flag.String("log", "", "write the history to this file (default: standard output)")
	trust := flag.Bool("trust", false, "trust a server's own certificate (for a local test server)")
	listDevices := flag.Bool("list-devices", false, "list sound devices and exit")
	flag.Parse()

	if *listDevices {
		for _, d := range openal.GetStrings(openal.AllDevicesSpecifier) {
			fmt.Println("output:", d)
		}
		for _, d := range openal.GetStrings(openal.CaptureDeviceSpecifier) {
			fmt.Println("input:", d)
		}
		return
	}

	out := os.Stdout
	if *logPath != "" {
		f, err := os.Create(*logPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		defer f.Close()
		out = f
	}
	log := automation.NewLog(out)
	path, err := settings.DefaultPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	s, err := settings.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	log.Add("line", "Settings: "+path)
	theUI := &ui{log: log}
	c := core.New(s, theUI, core.Options{})
	t := &target{c: c, s: s, log: log, ui: theUI, trust: *trust, quit: make(chan struct{})}
	if *script == "" {
		fmt.Fprintln(os.Stderr, "barnard-headless needs -script FILE")
		os.Exit(2)
	}
	f, err := os.Open(*script)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	err = automation.Run(f, t, log)
	f.Close()
	c.Close()
	time.Sleep(300 * time.Millisecond)
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAILED:", err)
		os.Exit(1)
	}
	log.Add("line", "PASSED")
}
