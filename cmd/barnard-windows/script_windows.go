//go:build windows

package main

// Barnard.exe -script FILE drives the real window for tests: each step does
// what a key press would (it puts the focus where a person would and then
// presses Enter through the same code), and "check names" asks Windows'
// accessibility layer (MSAA, oleacc) for the name of every control in every
// window and dialog, as a screen reader would.

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"git.stormux.org/storm/barnard/automation"
)

var scriptLogHook func(text string, speak bool)

type guiTarget struct {
	a   *app
	log *automation.Log
}

// onUI runs fn on the window's thread and waits for it.
func (t *guiTarget) onUI(fn func()) {
	done := make(chan struct{})
	t.a.post(func() { fn(); close(done) })
	select {
	case <-done:
	case <-time.After(30 * time.Second):
	}
}

func (t *guiTarget) Connect(name string) error {
	var err error
	t.onUI(func() {
		for i, s := range t.a.s.SavedServers {
			if strings.EqualFold(s.Name, name) {
				sendMessage(dlgItem(t.a.hwnd, IDC_SERVERS), LB_SETCURSEL, uintptr(i), 0)
				focusControl(t.a.hwnd, dlgItem(t.a.hwnd, IDC_SERVERS))
				t.a.enter() // Enter on the server list
				return
			}
		}
		err = fmt.Errorf("no server called %q in the list", name)
	})
	if err != nil {
		return err
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if t.a.c.Connected() {
			if _, ok := t.a.c.SelfChannel(); ok {
				time.Sleep(300 * time.Millisecond)
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("not connected after 30 seconds")
}

func (t *guiTarget) Join(channel string) error {
	var err error
	t.onUI(func() {
		for key, n := range t.a.tree.nodes {
			if !n.IsUser && strings.EqualFold(n.Name, channel) {
				focusControl(t.a.hwnd, t.a.tree.hwnd)
				t.a.tree.selectKey(key)
				t.a.enter() // Enter on the channel
				return
			}
		}
		err = fmt.Errorf("no channel %q in who is here", channel)
	})
	if err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		ok := false
		t.onUI(func() {
			for _, n := range t.a.tree.nodes {
				if !n.IsUser && n.Self && strings.EqualFold(n.Name, channel) {
					ok = true
				}
			}
		})
		if ok {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("not in %q after 10 seconds", channel)
}

func (t *guiTarget) Say(text string) error {
	t.onUI(func() {
		box := dlgItem(t.a.hwnd, IDC_MESSAGE)
		focusControl(t.a.hwnd, box)
		setText(box, text)
		t.a.enter() // Enter in the message box
	})
	return nil
}

func (t *guiTarget) PM(person, text string) error {
	session, ok := t.a.c.UserByName(person)
	if !ok {
		return fmt.Errorf("no one called %q", person)
	}
	t.a.c.SendPrivate(session, text)
	return nil
}

func (t *guiTarget) Play(file string) error { t.a.c.PlayFile(file); return nil }
func (t *guiTarget) StopFile() error        { t.a.c.StopFile(); return nil }
func (t *guiTarget) Talk(on bool) error     { t.a.c.SetTalking(on); return nil }
func (t *guiTarget) Record() error {
	t.onUI(func() { t.a.command(CMD_RECORD, 0, 0) })
	return nil
}

func (t *guiTarget) Quit() {
	t.onUI(func() { t.a.quit() })
}

func (t *guiTarget) Check(name string) error {
	switch name {
	case "names":
		var problems []string
		t.onUI(func() { problems = checkAllNames(t.a, t.log) })
		if len(problems) > 0 {
			return errors.New(strings.Join(problems, "; "))
		}
		return nil
	case "settings-file":
		if _, err := os.Stat(t.a.s.Path()); err != nil {
			return err
		}
		t.log.Add("line", "Settings file: "+t.a.s.Path())
		return nil
	case "status":
		t.log.Add("line", "Status: "+t.a.c.FullStatus())
		return nil
	case "speech":
		var method string
		t.onUI(func() {
			t.a.speaker.say("Sona Chat speech test", false)
			method = t.a.speaker.lastMethod
		})
		t.log.Add("line", "Speech went by: "+method)
		return nil
	case "quality":
		t.log.Add("line", "Quality: "+t.a.c.Quality().Text())
		return nil
	case "tree":
		t.onUI(func() {
			for _, n := range t.a.tree.nodes {
				t.log.Add("line", "Tree item: "+n.Text)
			}
		})
		return nil
	}
	if rest, ok := strings.CutPrefix(name, "quality "); ok {
		// "check quality high": what the quality command does, as the
		// settings dialog would.
		t.a.c.QualityCommand(rest)
		t.log.Add("line", "Quality: "+t.a.c.Quality().Text())
		return nil
	}
	return fmt.Errorf("unknown check %q", name)
}

func (a *app) runScript() {
	log := automation.NewLog(nil)
	scriptLogHook = func(text string, speak bool) { log.Add("line", text) }
	// The script's own steps go to the -log file too.
	if a.scriptLog != nil {
		log = automation.NewLog(a.scriptLog)
		scriptLogHook = func(text string, speak bool) { log.AddQuiet(text) }
	}
	t := &guiTarget{a: a, log: log}
	time.Sleep(500 * time.Millisecond)
	f, err := os.Open(a.scriptPath)
	if err != nil {
		a.Line("Script: "+err.Error(), false)
		return
	}
	defer f.Close()
	if err := automation.Run(f, t, log); err != nil {
		log.Add("line", "FAILED: "+err.Error())
		time.Sleep(300 * time.Millisecond)
		a.post(a.quit)
		return
	}
	log.Add("line", "PASSED")
}

// ---- accessible names ----

var iidIAccessible = windows.GUID{Data1: 0x618736e0, Data2: 0x3c3d, Data3: 0x11cf, Data4: [8]byte{0x81, 0x0c, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}}

const objidClient = 0xFFFFFFFC

type variant struct {
	vt         uint16
	r1, r2, r3 uint16
	val        int64
	pad        int64
}

// accName asks MSAA for a window's name, as a screen reader does. ok is
// false when MSAA itself is not available.
func accName(h HWND) (string, bool) {
	if pAccessibleObjectFromWindow.Find() != nil {
		return "", false
	}
	var acc uintptr
	hr, _, _ := pAccessibleObjectFromWindow.Call(h, objidClient, uintptr(unsafe.Pointer(&iidIAccessible)), uintptr(unsafe.Pointer(&acc)))
	if int32(hr) < 0 || acc == 0 {
		return "", false
	}
	defer comRelease(acc)
	vtbl := *(*[11]uintptr)(unsafe.Pointer(*(*uintptr)(unsafe.Pointer(acc))))
	self := variant{vt: 3} // VT_I4, CHILDID_SELF = 0
	var bstr *uint16
	hr, _, _ = syscall.SyscallN(vtbl[10], acc, uintptr(unsafe.Pointer(&self)), uintptr(unsafe.Pointer(&bstr)))
	if int32(hr) < 0 || bstr == nil {
		return "", true
	}
	defer pSysFreeString.Call(uintptr(unsafe.Pointer(bstr)))
	return windows.UTF16PtrToString(bstr), true
}

type control struct {
	hwnd  HWND
	class string
	id    int
	text  string
	style uint32
}

func children(parent HWND) []control {
	var list []control
	cb := syscall.NewCallback(func(h HWND, _ uintptr) uintptr {
		id, _, _ := pGetDlgCtrlID.Call(h)
		style, _, _ := pGetWindowLongPtrW.Call(h, GWL_STYLE)
		list = append(list, control{hwnd: h, class: className(h), id: int(int32(id)), text: getText(h), style: uint32(style)})
		return 1
	})
	pEnumChildWindows.Call(parent, cb, 0)
	return list
}

const wsTabStop = 0x00010000

// labelFor is the rule screen readers use for a box without a name of its
// own: the text of the static label just before it.
func labelFor(list []control, i int) string {
	for j := i - 1; j >= 0; j-- {
		if strings.EqualFold(list[j].class, "Static") {
			return list[j].text
		}
		if list[j].style&wsTabStop != 0 {
			return ""
		}
	}
	return ""
}

func checkNames(title string, h HWND, log *automation.Log) []string {
	var problems []string
	list := children(h)
	for i, c := range list {
		if strings.EqualFold(c.class, "Static") {
			continue
		}
		own := ""
		switch strings.ToLower(c.class) {
		case "button":
			own = c.text
		default:
			own = labelFor(list, i)
		}
		own = strings.ReplaceAll(own, "&", "")
		msaa, ok := accName(c.hwnd)
		msaa = strings.ReplaceAll(msaa, "&", "")
		name := own
		if ok && msaa != "" {
			name = msaa
		}
		via := "label"
		if ok && msaa != "" {
			via = "MSAA"
		}
		log.Add("line", fmt.Sprintf("Name check: %s: %s %d is %q (by %s; label %q)", title, c.class, c.id, name, via, own))
		if strings.TrimSpace(own) == "" && strings.TrimSpace(msaa) == "" {
			problems = append(problems, fmt.Sprintf("%s: %s %d has no name", title, c.class, c.id))
		}
	}
	return problems
}

// checkAllNames checks the main window and opens every dialog hidden, to
// check it too.
func checkAllNames(a *app, log *automation.Log) []string {
	problems := checkNames("main window", a.hwnd, log)
	for _, d := range []struct {
		id    int
		title string
		proc  uintptr
	}{
		{IDD_SERVER, "server dialog", 0},
		{IDD_SETTINGS, "settings dialog", 0},
		{IDD_MESSAGE, "private message dialog", 0},
		{IDD_TEXT, "help dialog", 0},
	} {
		h, _, _ := pCreateDialogParamW.Call(moduleHandle(), uintptr(d.id), a.hwnd, plainDialogCallback, 0)
		if h == 0 {
			problems = append(problems, d.title+" could not be opened")
			continue
		}
		problems = append(problems, checkNames(d.title, h, log)...)
		pDestroyWindow.Call(h)
	}
	return problems
}

var plainDialogCallback = syscall.NewCallback(func(h HWND, msg uint32, wparam, lparam uintptr) uintptr {
	if msg == WM_INITDIALOG {
		return 0
	}
	return 0
})
