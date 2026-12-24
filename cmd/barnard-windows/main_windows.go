//go:build windows

// Sona Chat: Storm Dragon's Barnard, the talking Mumble client, in
// a plain Windows window for people who use NVDA, JAWS or Narrator. The
// Mumble connection, the stereo sound and the recording are Barnard's own
// code (package core and the gumble packages); this is the window.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"git.stormux.org/storm/barnard/core"
	_ "git.stormux.org/storm/barnard/gumble/opus"
	"git.stormux.org/storm/barnard/keys"
	"git.stormux.org/storm/barnard/settings"
)

var version = "dev"

const (
	msgRun     = WM_APP + 1 // run queued functions on the window's thread
	msgTalkOn  = WM_APP + 2 // the hold-to-talk key went down
	msgTalkOff = WM_APP + 3 // and up
	hotkeyTalk = 1
)

type historyLine struct {
	at   time.Time
	text string
}

type app struct {
	hwnd    HWND
	s       *settings.Settings
	c       *core.Core
	accel   uintptr
	speaker *speaker

	queueMu sync.Mutex
	queue   []func()

	refreshPending bool
	refreshMu      sync.Mutex

	tree    *treeView
	history []historyLine

	talkKeyRegistered bool
	hook              uintptr
	holdKey           keys.Key
	holding           bool

	trustForTests  bool
	scriptPath     string
	scriptLog      *os.File
	connectAtStart bool
	quitting       bool
}

var theApp *app

func main() {
	runtime.LockOSThread()
	configPath := flag.String("config", "", "settings file (default %APPDATA%\\Sona Chat\\sona-chat.toml)")
	script := flag.String("script", "", "run an automation script (for tests)")
	logPath := flag.String("log", "", "write the chat history to this file as well (for tests)")
	trust := flag.Bool("trust", false, "trust a server's own certificate without asking (for tests)")
	connect := flag.Bool("connect", false, "connect to the default server at once")
	flag.Parse()

	path := *configPath
	if path == "" {
		p, err := settings.DefaultPath()
		if err != nil {
			fatal("Sona Chat cannot find your settings folder: " + err.Error())
		}
		path = p
	}
	s, err := settings.Load(path)
	if err != nil {
		fatal(err.Error())
	}
	if d := strings.TrimSpace(s.AudioDriver); d != "" && os.Getenv("ALSOFT_DRIVERS") == "" {
		os.Setenv("ALSOFT_DRIVERS", d)
	}
	if os.Getenv("ALSOFT_LOGLEVEL") == "" {
		os.Setenv("ALSOFT_LOGLEVEL", "0")
	}

	a := &app{s: s, trustForTests: *trust, scriptPath: *script, connectAtStart: *connect}
	theApp = a
	if *logPath != "" {
		if f, err := os.Create(*logPath); err == nil {
			a.scriptLog = f
		}
	}
	a.c = core.New(s, a, core.Options{})

	// COM for UI Automation, MSAA and the file dialog, on the window's
	// thread (single-threaded apartment). Not OleInitialize: nothing here
	// needs OLE's clipboard or drag and drop.
	const coinitApartmentThreaded = 0x2
	pCoInitializeEx.Call(0, coinitApartmentThreaded)
	icc := INITCOMMONCONTROLSEX{Size: uint32(unsafe.Sizeof(INITCOMMONCONTROLSEX{})), ICC: ICC_WIN95_CLASSES | ICC_STANDARD_CLASSES}
	pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	hwnd, _, callErr := pCreateDialogParamW.Call(moduleHandle(), IDD_MAIN, 0, mainProcCallback, 0)
	if hwnd == 0 {
		fatal("Sona Chat could not open its window: " + callErr.Error())
	}
	pShowWindow.Call(hwnd, SW_SHOW)
	pSetForegroundWindow.Call(hwnd)
	a.messageLoop()
	a.c.Close()
	if a.scriptLog != nil {
		a.scriptLog.Close()
	}
}

func fatal(text string) {
	messageBox(0, text, "Sona Chat", MB_OK|MB_ICONERROR)
	os.Exit(1)
}

func (a *app) messageLoop() {
	var msg MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		if a.hwnd != 0 && (msg.Hwnd == a.hwnd || isChildOf(msg.Hwnd, a.hwnd)) {
			if msg.Message == WM_KEYDOWN && a.plainKey(msg.Hwnd, uint16(msg.WParam)) {
				continue // no WM_CHAR follows, as the message is not translated
			}
			if a.accel != 0 {
				if t, _, _ := pTranslateAcceleratorW.Call(a.hwnd, a.accel, uintptr(unsafe.Pointer(&msg))); t != 0 {
					continue
				}
			}
			if d, _, _ := pIsDialogMessageW.Call(a.hwnd, uintptr(unsafe.Pointer(&msg))); d != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

var pGetParent = user32.NewProc("GetParent")

// plainKey handles Barnard's plain letter keys of the window: M (the
// MuteToggle key) mutes or unmutes you, wherever the focus is except in a
// text box, where it types. In Who is here the tree handles it itself (it
// mutes the chosen person for you). It returns true when the key was used.
func (a *app) plainKey(h HWND, vk uint16) bool {
	if !noModifiers() || h == a.tree.hwnd || className(h) == "Edit" {
		return false
	}
	k, err := keys.Parse(a.s.Hotkeys.MuteToggle)
	if err != nil || k.Mods != 0 || k.VK != vk {
		return false
	}
	go a.c.ToggleSelfMute()
	return true
}

func isChildOf(h, parent HWND) bool {
	for i := 0; h != 0 && i < 8; i++ {
		p, _, _ := pGetParent.Call(h)
		if p == parent {
			return true
		}
		h = p
	}
	return false
}

// post runs fn on the window's thread. Safe from any goroutine.
func (a *app) post(fn func()) {
	a.queueMu.Lock()
	a.queue = append(a.queue, fn)
	a.queueMu.Unlock()
	if a.hwnd != 0 {
		postMessage(a.hwnd, msgRun, 0, 0)
	}
}

func (a *app) runQueued() {
	a.queueMu.Lock()
	q := a.queue
	a.queue = nil
	a.queueMu.Unlock()
	for _, fn := range q {
		fn()
	}
}

// Line is core.UI: a line for the chat history, maybe spoken.
func (a *app) Line(text string, speak bool) {
	at := time.Now()
	a.post(func() { a.addLine(at, text, speak) })
}

// Changed is core.UI: refresh the tree, the title and the menus soon.
func (a *app) Changed() {
	a.refreshMu.Lock()
	if a.refreshPending {
		a.refreshMu.Unlock()
		return
	}
	a.refreshPending = true
	a.refreshMu.Unlock()
	a.post(func() {
		a.refreshMu.Lock()
		a.refreshPending = false
		a.refreshMu.Unlock()
		a.refresh()
	})
}

const maxHistoryLines = 3000

func (a *app) formatLine(l historyLine) string {
	if a.s.Timestamps {
		return fmt.Sprintf("%s [%s]", l.text, l.at.Format("15:04:05"))
	}
	return l.text
}

func (a *app) addLine(at time.Time, text string, speak bool) {
	l := historyLine{at: at, text: text}
	a.history = append(a.history, l)
	if a.scriptLog != nil {
		kind := "line"
		if speak {
			kind = "speak"
		}
		fmt.Fprintf(a.scriptLog, "%s %s %s\n", at.Format("15:04:05.000"), kind, text)
		a.scriptLog.Sync()
	}
	if scriptLogHook != nil {
		scriptLogHook(text, speak)
	}
	if a.hwnd == 0 {
		return
	}
	h := dlgItem(a.hwnd, IDC_HISTORY)
	if len(a.history) > maxHistoryLines {
		a.history = a.history[len(a.history)-maxHistoryLines*2/3:]
		a.renderHistory()
	} else {
		a.appendHistory(h, a.formatLine(l))
	}
	if speak && a.s.SpeakEvents && a.speaker != nil {
		important := strings.HasPrefix(text, "Private message from")
		a.speaker.say(text, important)
	}
}

func (a *app) appendHistory(h HWND, text string) {
	length := uintptr(len(utf16Of(getText(h))))
	var start, end uint32
	sendMessage(h, EM_GETSEL, uintptr(unsafe.Pointer(&start)), uintptr(unsafe.Pointer(&end)))
	hasFocus := focused() == h
	prefix := ""
	if length > 0 {
		prefix = "\r\n"
	}
	sendMessage(h, EM_SETSEL, length, length)
	sendMessage(h, EM_REPLACESEL, 0, ptr(prefix+text))
	if hasFocus {
		// Someone reading the history keeps their place.
		sendMessage(h, EM_SETSEL, uintptr(start), uintptr(end))
	} else {
		sendMessage(h, EM_SCROLLCARET, 0, 0)
	}
}

func utf16Of(s string) []uint16 {
	u, _ := syscall.UTF16FromString(s)
	if len(u) > 0 {
		return u[:len(u)-1]
	}
	return u
}

func (a *app) renderHistory() {
	lines := make([]string, len(a.history))
	for i, l := range a.history {
		lines[i] = a.formatLine(l)
	}
	h := dlgItem(a.hwnd, IDC_HISTORY)
	setText(h, strings.Join(lines, "\r\n"))
	n := uintptr(len(utf16Of(getText(h))))
	sendMessage(h, EM_SETSEL, n, n)
	sendMessage(h, EM_SCROLLCARET, 0, 0)
}

// refresh brings the tree, the title and the menu ticks up to date.
func (a *app) refresh() {
	if a.hwnd == 0 {
		return
	}
	a.tree.update(a.c.Tree())
	title := "Sona Chat"
	if status := a.c.Status(); status != "" {
		title = "Sona Chat: " + status
	}
	setText(a.hwnd, title)
	menu, _, _ := pGetMenu.Call(a.hwnd)
	check := func(id int, on bool) {
		f := uintptr(MF_BYCOMMAND | MF_UNCHECKED)
		if on {
			f = MF_BYCOMMAND | MF_CHECKED
		}
		pCheckMenuItem.Call(menu, uintptr(id), f)
	}
	check(CMD_TALK, a.c.Transmitting())
	check(CMD_SELF_MUTE, a.c.SelfMuted())
	check(CMD_SELF_DEAFEN, a.c.SelfDeafened())
	check(CMD_RECORD, a.c.Recording())
	check(CMD_NOISE, a.s.NoiseSuppressionEnabled)
	check(CMD_AGC, a.s.AGCEnabled)
	check(CMD_TIMESTAMPS, a.s.Timestamps)
	// Monitor my audio and Test my microphone: the menu, the two check
	// boxes and the volume slider show what is on.
	monitor, testing := a.c.Monitoring(), a.c.MicTesting()
	check(CMD_MONITOR, monitor)
	check(CMD_MIC_TEST, testing)
	if isChecked(a.hwnd, IDC_MONITOR) != monitor {
		setChecked(a.hwnd, IDC_MONITOR, monitor)
	}
	if isChecked(a.hwnd, IDC_MICTEST) != testing {
		setChecked(a.hwnd, IDC_MICTEST, testing)
	}
	slider := dlgItem(a.hwnd, IDC_MONITOR_VOL)
	if pos := monitorPercent(a.c.MonitorVolume()); int(sendMessage(slider, TBM_GETPOS, 0, 0)) != pos {
		sendMessage(slider, TBM_SETPOS, 1, uintptr(pos))
	}
}

func monitorPercent(v float32) int { return int(v*100 + 0.5) }

// ---- the main window ----

var mainProcCallback = syscall.NewCallback(func(hwnd HWND, msg uint32, wparam, lparam uintptr) uintptr {
	a := theApp
	switch msg {
	case WM_INITDIALOG:
		a.hwnd = hwnd
		a.init()
		return 0 // focus was set by init
	case msgRun:
		a.runQueued()
		return 1
	case msgTalkOn:
		a.c.SetTalking(true)
		return 1
	case msgTalkOff:
		a.c.SetTalking(false)
		return 1
	case WM_HOTKEY:
		if wparam == hotkeyTalk {
			go a.c.ToggleTalking()
		}
		return 1
	case WM_SIZE:
		a.layout()
		return 1
	case WM_HSCROLL:
		// The monitor volume slider moved (keys, mouse or touch). The
		// screen reader reads the slider's new value itself.
		if HWND(lparam) == dlgItem(hwnd, IDC_MONITOR_VOL) {
			pos := int(sendMessage(HWND(lparam), TBM_GETPOS, 0, 0))
			if pos != monitorPercent(a.c.MonitorVolume()) {
				go a.c.SetMonitorVolume(float32(pos) / 100)
			}
			return 1
		}
		return 0
	case WM_GETMINMAXINFO:
		mm := (*[10]int32)(unsafe.Pointer(lparam))
		mm[6], mm[7] = 480, 360 // ptMinTrackSize
		return 1
	case WM_COMMAND:
		a.command(int(loword(wparam)), int(hiword(wparam)), lparam)
		return 1
	case WM_NOTIFY:
		hdr := (*NMHDR)(unsafe.Pointer(lparam))
		if hdr.IdFrom == IDC_TREE && hdr.Code == NM_DBLCLK {
			a.treeEnter()
			return 1
		}
		return 0
	case WM_CONTEXTMENU:
		if HWND(wparam) == dlgItem(hwnd, IDC_TREE) {
			a.treeMenu()
			return 1
		}
		return 0
	case WM_CLOSE:
		a.quit()
		return 1
	case WM_DESTROY:
		pPostQuitMessage.Call(0)
		return 1
	}
	return 0
})

func (a *app) init() {
	icon, _, _ := pLoadIconW.Call(moduleHandle(), 1)
	if icon != 0 {
		sendMessage(a.hwnd, WM_SETICON, 1, icon)
		sendMessage(a.hwnd, WM_SETICON, 0, icon)
	}
	a.speaker = newSpeaker(a.hwnd)
	a.tree = newTreeView(a, dlgItem(a.hwnd, IDC_TREE))
	sendMessage(dlgItem(a.hwnd, IDC_HISTORY), EM_SETLIMITTEXT, 8<<20, 0)
	subclass(dlgItem(a.hwnd, IDC_HISTORY), historySubclass, 1)
	sendMessage(dlgItem(a.hwnd, IDC_MESSAGE), EM_SETLIMITTEXT, 5000, 0)
	slider := dlgItem(a.hwnd, IDC_MONITOR_VOL)
	sendMessage(slider, TBM_SETRANGE, 1, uintptr(100<<16))
	sendMessage(slider, TBM_SETLINESIZE, 0, 10)
	sendMessage(slider, TBM_SETPAGESIZE, 0, 10)
	a.fillServers(-1)
	a.buildAccelerators()
	a.registerTalkKey()
	a.layout()
	a.refresh()
	a.addLine(time.Now(), "Sona Chat "+version+". Press F1 for the keys.", false)
	focusControl(a.hwnd, dlgItem(a.hwnd, IDC_SERVERS))
	if a.scriptPath != "" {
		go a.runScript()
	} else if a.connectAtStart {
		a.post(a.connectSelected)
	}
}

// historySubclass stops the dialog from selecting all of the history when
// it gets the focus, which a screen reader would read out in full.
var historySubclass = syscall.NewCallback(func(hwnd HWND, msg uint32, wparam, lparam, id, data uintptr) uintptr {
	r, _, _ := pDefSubclassProc.Call(hwnd, uintptr(msg), wparam, lparam)
	if msg == WM_GETDLGCODE {
		return r &^ DLGC_HASSETSEL
	}
	return r
})

func subclass(h HWND, proc uintptr, id uintptr) {
	pSetWindowSubclass.Call(h, proc, id, 0)
}

// dlu converts dialog units to pixels for this window's font.
func (a *app) dlu(x, y int32) (int32, int32) {
	r := RECT{0, 0, x, y}
	pMapDialogRect.Call(a.hwnd, uintptr(unsafe.Pointer(&r)))
	return r.Right, r.Bottom
}

func (a *app) layout() {
	if a.hwnd == 0 {
		return
	}
	var rc RECT
	pGetClientRect.Call(a.hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := rc.Right, rc.Bottom
	m, labelH := a.dlu(7, 9)
	_, editH := a.dlu(0, 14)
	_, gap := a.dlu(0, 4)
	leftW := w * 38 / 100
	if leftW < 200 {
		leftW = 200
	}
	move := func(id int, x, y, cx, cy int32) {
		if cx < 1 {
			cx = 1
		}
		if cy < 1 {
			cy = 1
		}
		pMoveWindow.Call(dlgItem(a.hwnd, id), uintptr(x), uintptr(y), uintptr(cx), uintptr(cy), 1)
	}
	colW := leftW - 2*m
	// left column: servers, buttons, who is here
	y := m
	move(IDC_SERVERS_LABEL, m, y, colW, labelH)
	y += labelH + 2
	listH := (h - m) * 22 / 100
	move(IDC_SERVERS, m, y, colW, listH)
	y += listH + gap
	bw := (colW - 3*gap) / 4
	move(IDC_CONNECT, m, y, bw, editH)
	move(IDC_ADD, m+bw+gap, y, bw, editH)
	move(IDC_EDIT, m+2*(bw+gap), y, bw, editH)
	move(IDC_REMOVE, m+3*(bw+gap), y, colW-3*(bw+gap), editH)
	y += editH + gap*2
	move(IDC_TREE_LABEL, m, y, colW, labelH)
	y += labelH + 2
	move(IDC_TREE, m, y, colW, h-m-y)
	// right column: history and message box
	x := leftW
	rw := w - x - m
	y = m
	move(IDC_HISTORY_LABEL, x, y, rw, labelH)
	y += labelH + 2
	histH := h - y - m - 2*editH - labelH - 2 - 2*gap
	move(IDC_HISTORY, x, y, rw, histH)
	y += histH + gap
	move(IDC_MESSAGE_LABEL, x, y, rw, labelH)
	y += labelH + 2
	move(IDC_MESSAGE, x, y, rw, editH)
	// Under the message box: Monitor my audio, Test my microphone and the
	// monitor volume.
	y += editH + gap
	checkW := rw * 26 / 100
	move(IDC_MONITOR, x, y, checkW, editH)
	move(IDC_MICTEST, x+checkW+gap, y, checkW, editH)
	lx := x + 2*(checkW+gap)
	labelW := rw * 18 / 100
	move(IDC_MONITOR_VOL_LABEL, lx, y+(editH-labelH)/2, labelW, labelH)
	move(IDC_MONITOR_VOL, lx+labelW, y, x+rw-lx-labelW, editH)
}

// ---- the server list ----

func serverLine(s settings.SavedServer) string {
	line := s.Name + ", " + s.Address()
	if s.Username != "" {
		line += ", as " + s.Username
	}
	return line
}

func (a *app) fillServers(selected int) {
	list := dlgItem(a.hwnd, IDC_SERVERS)
	sendMessage(list, LB_RESETCONTENT, 0, 0)
	def := -1
	for i, s := range a.s.SavedServers {
		sendMessage(list, LB_ADDSTRING, 0, ptr(serverLine(s)))
		if s.Address() == a.s.DefaultServer && def < 0 {
			def = i
		}
	}
	if selected < 0 {
		selected = def
	}
	if selected < 0 && len(a.s.SavedServers) > 0 {
		selected = 0
	}
	if selected >= len(a.s.SavedServers) {
		selected = len(a.s.SavedServers) - 1
	}
	sendMessage(list, LB_SETCURSEL, uintptr(selected), 0)
}

func (a *app) selectedServer() int {
	r := sendMessage(dlgItem(a.hwnd, IDC_SERVERS), LB_GETCURSEL, 0, 0)
	i := int(int32(r))
	if i < 0 || i >= len(a.s.SavedServers) {
		return -1
	}
	return i
}

func (a *app) connectSelected() {
	i := a.selectedServer()
	if i < 0 {
		a.addLine(time.Now(), "Choose a server in the server list first", true)
		return
	}
	a.connectTo(a.s.SavedServers[i], nil)
}

func (a *app) connectTo(server settings.SavedServer, done func(error)) {
	a.addLine(time.Now(), "Connecting to "+server.Name, true)
	_ = a.s.Update(func(s *settings.Settings) { s.DefaultServer = server.Address() })
	a.c.Connect(server, func(err error) {
		a.post(func() {
			if err == nil {
				a.refresh()
				focusControl(a.hwnd, dlgItem(a.hwnd, IDC_TREE))
				a.tree.selectSelf()
				if done != nil {
					done(nil)
				}
				return
			}
			var untrusted *core.UntrustedCertificateError
			if errors.As(err, &untrusted) {
				if a.trustForTests || a.askTrust(untrusted) {
					a.trust(untrusted)
					trusted := untrusted.Server
					trusted.Fingerprint = untrusted.Fingerprint
					a.connectTo(trusted, done)
					return
				}
				a.addLine(time.Now(), "Not connected: the certificate was not trusted", true)
			} else {
				a.addLine(time.Now(), "Could not connect to "+server.Name+": "+err.Error(), true)
			}
			if done != nil {
				done(err)
			}
		})
	})
}

func (a *app) askTrust(e *core.UntrustedCertificateError) bool {
	text := fmt.Sprintf("The server %s has a certificate that Windows does not know. "+
		"Many Mumble servers make their own certificate, so this is common.\n\n"+
		"Its fingerprint is %s.\n\n"+
		"Connect, and trust this certificate from now on?", e.Server.Name, e.Fingerprint)
	return messageBox(a.hwnd, text, "Certificate", MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2) == IDYES
}

func (a *app) trust(e *core.UntrustedCertificateError) {
	_ = a.s.Update(func(s *settings.Settings) {
		for i := range s.SavedServers {
			if s.SavedServers[i].Address() == e.Server.Address() {
				s.SavedServers[i].Fingerprint = e.Fingerprint
			}
		}
	})
}

func (a *app) addServer() {
	srv := settings.SavedServer{Port: 64738}
	if !serverDialog(a.hwnd, &srv, "New server") {
		return
	}
	_ = a.s.Update(func(s *settings.Settings) { s.SavedServers = append(s.SavedServers, srv) })
	a.fillServers(len(a.s.SavedServers) - 1)
	focusControl(a.hwnd, dlgItem(a.hwnd, IDC_SERVERS))
}

func (a *app) editServer() {
	i := a.selectedServer()
	if i < 0 {
		return
	}
	srv := a.s.SavedServers[i]
	before := srv.Address()
	if !serverDialog(a.hwnd, &srv, "Edit server") {
		return
	}
	if srv.Address() != before {
		srv.Fingerprint = "" // another server: its certificate is not trusted yet
	}
	_ = a.s.Update(func(s *settings.Settings) { s.SavedServers[i] = srv })
	a.fillServers(i)
	focusControl(a.hwnd, dlgItem(a.hwnd, IDC_SERVERS))
}

func (a *app) removeServer() {
	i := a.selectedServer()
	if i < 0 {
		return
	}
	name := a.s.SavedServers[i].Name
	if messageBox(a.hwnd, "Remove "+name+" from the server list?", "Remove server", MB_YESNO|MB_ICONQUESTION) != IDYES {
		return
	}
	_ = a.s.Update(func(s *settings.Settings) {
		s.SavedServers = append(s.SavedServers[:i:i], s.SavedServers[i+1:]...)
	})
	a.fillServers(i)
	a.addLine(time.Now(), name+" removed", true)
	focusControl(a.hwnd, dlgItem(a.hwnd, IDC_SERVERS))
}

// ---- commands ----

func (a *app) command(id, code int, lparam uintptr) {
	switch id {
	case IDOK:
		a.enter()
	case IDCANCEL:
		// Escape does not close Barnard; the close button and Alt+F4 do.
	case IDC_SERVERS:
		if code == LBN_DBLCLK {
			a.connectSelected()
		}
	case IDC_CONNECT, CMD_CONNECT:
		a.connectSelected()
	case CMD_DISCONNECT:
		if a.c.Connected() || a.c.Connecting() {
			a.c.Disconnect()
		} else {
			a.addLine(time.Now(), "Not connected", true)
		}
	case IDC_ADD, CMD_ADD_SERVER:
		a.addServer()
	case IDC_EDIT, CMD_EDIT_SERVER:
		a.editServer()
	case IDC_REMOVE, CMD_REMOVE_SERVER:
		a.removeServer()
	case CMD_SETTINGS:
		a.settingsDialog()
	case CMD_DEVICES:
		a.devicesDialog()
	case CMD_QUALITY:
		a.qualityDialog()
	case CMD_EXIT:
		a.quit()
	case CMD_TALK:
		go a.c.ToggleTalking()
	case CMD_SELF_MUTE:
		go a.c.ToggleSelfMute()
	case CMD_SELF_DEAFEN:
		go a.c.ToggleSelfDeafen()
	case CMD_MIC_UP, CMD_MIC_DOWN:
		change := float32(0.1)
		if id == CMD_MIC_DOWN {
			change = -0.1
		}
		v := a.c.SetMicVolume(a.s.MicVolume + change)
		a.addLine(time.Now(), fmt.Sprintf("Microphone volume %d%%", int(v*100+0.5)), true)
	case CMD_PLAY_FILE:
		if name := openSoundFile(a.hwnd); name != "" {
			go a.c.PlayFile(name)
		}
	case CMD_STOP_FILE:
		go a.c.StopFile()
	case CMD_RECORD:
		go a.c.ToggleRecording()
	case IDC_MONITOR:
		on := isChecked(a.hwnd, IDC_MONITOR)
		go a.c.SetMonitor(on)
	case CMD_MONITOR:
		go a.c.ToggleMonitor()
	case IDC_MICTEST:
		on := isChecked(a.hwnd, IDC_MICTEST)
		go a.c.SetMicTest(on)
	case CMD_MIC_TEST:
		go a.c.ToggleMicTest()
	case CMD_MONITOR_UP:
		go a.c.ChangeMonitorVolume(0.1)
	case CMD_MONITOR_DOWN:
		go a.c.ChangeMonitorVolume(-0.1)
	case CMD_NOISE:
		go a.c.ToggleNoiseSuppression()
	case CMD_AGC:
		go a.c.ToggleAGC()
	case CMD_JOIN:
		if n := a.tree.selected(); n != nil && !n.IsUser {
			go a.c.Join(n.ID)
		} else if n != nil {
			a.addLine(time.Now(), "Choose a channel in who is here", true)
		}
	case CMD_PM:
		a.privateMessage()
	case CMD_LOUDER:
		a.volume(0.1)
	case CMD_QUIETER:
		a.volume(-0.1)
	case CMD_RESET_VOLUME:
		a.resetVolume()
	case CMD_MUTE_FOR_ME:
		a.muteForMe()
	case CMD_GO_SERVERS:
		focusControl(a.hwnd, dlgItem(a.hwnd, IDC_SERVERS))
	case CMD_GO_TREE:
		focusControl(a.hwnd, dlgItem(a.hwnd, IDC_TREE))
	case CMD_GO_HISTORY:
		focusControl(a.hwnd, dlgItem(a.hwnd, IDC_HISTORY))
	case CMD_GO_MESSAGE:
		focusControl(a.hwnd, dlgItem(a.hwnd, IDC_MESSAGE))
	case CMD_TIMESTAMPS:
		_ = a.s.Update(func(s *settings.Settings) { s.Timestamps = !s.Timestamps })
		a.renderHistory()
		a.refresh()
		if a.s.Timestamps {
			a.speaker.say("Times shown", false)
		} else {
			a.speaker.say("Times hidden", false)
		}
	case CMD_CLEAR:
		a.history = nil
		a.renderHistory()
		a.speaker.say("Chat history cleared", false)
	case CMD_STATUS:
		go a.c.SayStatus()
	case CMD_KEYS:
		textDialog(a.hwnd, "Keys and help", a.keysHelp())
	case CMD_ABOUT:
		textDialog(a.hwnd, "About Sona Chat", aboutText())
	}
}

// enter is the Enter key: what it does depends on where the focus is.
func (a *app) enter() {
	switch focused() {
	case dlgItem(a.hwnd, IDC_SERVERS), dlgItem(a.hwnd, IDC_CONNECT):
		a.connectSelected()
	case dlgItem(a.hwnd, IDC_ADD):
		a.addServer()
	case dlgItem(a.hwnd, IDC_EDIT):
		a.editServer()
	case dlgItem(a.hwnd, IDC_REMOVE):
		a.removeServer()
	case dlgItem(a.hwnd, IDC_TREE):
		a.treeEnter()
	case dlgItem(a.hwnd, IDC_MESSAGE):
		box := dlgItem(a.hwnd, IDC_MESSAGE)
		text := getText(box)
		if strings.TrimSpace(text) == "" {
			return
		}
		setText(box, "")
		go a.c.SendChat(text)
	}
}

func (a *app) treeEnter() {
	n := a.tree.selected()
	if n == nil {
		return
	}
	if n.IsUser {
		a.privateMessage()
	} else {
		go a.c.Join(n.ID)
	}
}

func (a *app) treeMenu() {
	n := a.tree.selected()
	if n == nil {
		return
	}
	menu, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(menu)
	item := func(id int, text string) { pAppendMenuW.Call(menu, MF_STRING, uintptr(id), ptr(text)) }
	h := a.s.Hotkeys
	if n.IsUser {
		if !n.Self {
			item(CMD_PM, "Send a &private message...\tEnter")
		}
		item(CMD_LOUDER, "&Louder for me\t"+h.VolumeUp)
		item(CMD_QUIETER, "&Quieter for me\t"+h.VolumeDown)
		item(CMD_RESET_VOLUME, "&Normal volume\t"+h.VolumeReset)
		if n.Self {
			item(CMD_MUTE_FOR_ME, "&Mute myself\t"+h.MuteToggle)
		} else {
			item(CMD_MUTE_FOR_ME, "&Mute for me\t"+h.MuteToggle)
		}
	} else {
		item(CMD_JOIN, "&Join this channel\tEnter")
		item(CMD_MUTE_FOR_ME, "&Mute this channel for me\t"+h.MuteToggle)
		item(CMD_LOUDER, "&Louder for me, everyone here")
		item(CMD_QUIETER, "&Quieter for me, everyone here")
		item(CMD_RESET_VOLUME, "&Normal volume, everyone here")
	}
	if a.c.Connected() {
		a.adminMenu(menu, n)
	}
	var r RECT
	a.tree.itemRect(&r)
	pt := struct{ X, Y int32 }{r.Left + 20, r.Bottom}
	pClientToScreen.Call(a.tree.hwnd, uintptr(unsafe.Pointer(&pt)))
	cmd, _, _ := pTrackPopupMenu.Call(menu, TPM_RETURNCMD|TPM_LEFTALIGN, uintptr(pt.X), uintptr(pt.Y), 0, a.hwnd, 0)
	if cmd != 0 && !a.adminCommand(n, int(cmd)) {
		a.command(int(cmd), 0, 0)
	}
}

func (a *app) volume(change float32) {
	n := a.tree.selected()
	if n == nil {
		return
	}
	if n.IsUser {
		go func() {
			level := a.c.ChangeVolume([]uint32{n.ID}, change)
			if level >= 0 {
				a.post(func() { a.speaker.say(fmt.Sprintf("%d%%", level), false) })
			}
		}()
		return
	}
	go func() {
		level := a.c.ChangeVolume(a.c.ChannelSessions(n.ID), change)
		if level >= 0 {
			a.post(func() { a.speaker.say(fmt.Sprintf("Everyone in %s, %d%%", n.Name, level), false) })
		}
	}()
}

func (a *app) resetVolume() {
	n := a.tree.selected()
	if n == nil {
		return
	}
	sessions := []uint32{n.ID}
	if !n.IsUser {
		sessions = a.c.ChannelSessions(n.ID)
	}
	go func() {
		a.c.ResetVolume(sessions)
		a.post(func() { a.speaker.say("Normal volume", false) })
	}()
}

func (a *app) muteForMe() {
	n := a.tree.selected()
	if n == nil {
		return
	}
	if n.IsUser {
		go a.c.ToggleMuteUser(n.ID)
	} else {
		go a.c.ToggleMuteChannel(n.ID)
	}
}

func (a *app) privateMessage() {
	n := a.tree.selected()
	if n == nil || !n.IsUser {
		a.addLine(time.Now(), "Choose a person in who is here first", true)
		return
	}
	if n.Self {
		a.addLine(time.Now(), "That is you", true)
		return
	}
	if text, ok := messageDialog(a.hwnd, n.Name); ok {
		go a.c.SendPrivate(n.ID, text)
	}
}

func (a *app) quit() {
	if a.quitting {
		return
	}
	a.quitting = true
	a.unregisterTalkKey()
	if a.accel != 0 {
		pDestroyAcceleratorTable.Call(a.accel)
	}
	pDestroyWindow.Call(a.hwnd)
	a.hwnd = 0
}

func aboutText() string {
	return strings.Join([]string{
		"Sona Chat " + version,
		"A talking Mumble voice chat program for Windows, for people who use a screen reader.",
		"",
		"Sona Chat is based on Barnard by Storm Dragon (git.stormux.org/storm/barnard),",
		"which continued bmmcginty's original Barnard. The Mumble connection,",
		"the stereo sound, file playback and recording are Barnard's own code.",
		"",
		"It keeps Barnard's stereo: a stereo microphone is sent in stereo,",
		"other people are heard in stereo, and files are sent in stereo.",
		"",
		"Free software under the GNU General Public License, version 2 only.",
		"See LICENSE.txt next to SonaChat.exe.",
		"",
		"It uses gumble (Mumble), OpenAL Soft (sound), Opus and RNNoise.",
		"",
		"Settings: " + theApp.s.Path(),
	}, "\r\n")
}

func (a *app) keysHelp() string {
	h := a.s.Hotkeys
	talk := "off"
	if a.s.TalkKey.Enabled {
		talk = a.s.TalkKey.Key
		if a.s.TalkKey.Hold {
			talk += ", hold it down to talk"
		} else {
			talk += ", press once to talk and again to stop"
		}
	}
	lines := []string{
		"Sona Chat's window has four parts. Tab moves between them:",
		"the server list, who is here, the chat history and the message box.",
		"",
		"Server list: Enter connects. The buttons after it add, edit and remove servers.",
		"Who is here: the channels and the people in them.",
		"  Enter on a channel joins it. Enter on a person sends a private message.",
		"  " + h.VolumeUp + " and " + h.VolumeDown + ": a person louder or quieter, for you only.",
		"  " + h.VolumeReset + ": normal volume. " + h.MuteToggle + ": mute or unmute for you only.",
		"  On yourself, " + h.MuteToggle + " mutes you for everyone.",
		"  The Applications key or Shift+F10 opens a menu with all of these.",
		"Message box: type, then Enter sends to your channel.",
		"",
		"Keys anywhere in the window:",
		"  " + h.Talk + ": talk on or off",
		"  " + h.SelfMuteToggle + ": mute yourself. " + h.SelfDeafenToggle + ": deafen yourself",
		"  " + h.RecordToggle + ": record on or off",
		"  " + h.PlayFile + ": play a file in stereo. " + h.StopFile + ": stop it",
		"  " + h.PrivateMessage + ": private message to the person chosen in who is here",
		"  " + h.Status + ": say the status",
		"  " + h.NoiseSuppressionToggle + ": noise suppression. " + h.AGCToggle + ": automatic microphone level",
		"  " + h.MonitorToggle + ": Monitor my audio on or off: hear yourself as the others hear you",
		"  " + h.MicTestToggle + ": Test my microphone on or off: hear yourself, nothing is sent",
		"  " + h.MonitorVolumeUp + " and " + h.MonitorVolumeDown + ": the monitor louder or quieter",
		"  " + h.ToggleTimestamps + ": times in the chat history. " + h.ClearOutput + ": clear the history",
		"  Ctrl+1 to Ctrl+4: go to the server list, who is here, the history, the message box",
		"  " + h.HelpMenu + ": this help. " + h.Exit + " or Alt+F4: exit",
		"",
		"Talk key from any program: " + talk + ". Change it in Settings, in the Server menu.",
		"",
		"Monitor my audio (" + h.MonitorToggle + ", the check box under the message box, or the Audio menu)",
		"plays your own voice while you talk, exactly as the others hear it: after the",
		"audio quality, encoded and decoded again. Use it to check your microphone level,",
		"the quality and noise. It is off until you turn it on. Test my microphone",
		"(" + h.MicTestToggle + ") does the same when you are not talking or not connected,",
		"and sends nothing. Monitor volume: the slider after them, or " + h.MonitorVolumeUp + " and " + h.MonitorVolumeDown + ".",
		"Use headphones: from speakers, the microphone hears you again and you get an echo.",
		"",
		"Stereo: Sona Chat sends a stereo microphone in stereo, plays other people",
		"in stereo, and sends files in stereo. Choose a stereo microphone in Settings.",
		"Files: WAV, FLAC and Ogg Vorbis play as they are. Other files and web",
		"addresses need ffmpeg.exe next to SonaChat.exe.",
		"",
		"The keys are in your settings file, which you can change while Sona Chat is closed:",
		a.s.Path(),
	}
	return strings.Join(lines, "\r\n")
}

// ---- keys ----

type accelEntry struct {
	key string
	cmd int
}

func (a *app) buildAccelerators() {
	h := a.s.Hotkeys
	entries := []accelEntry{
		{h.Talk, CMD_TALK}, {h.SelfMuteToggle, CMD_SELF_MUTE}, {h.SelfDeafenToggle, CMD_SELF_DEAFEN},
		{h.RecordToggle, CMD_RECORD}, {h.Exit, CMD_EXIT}, {h.ToggleTimestamps, CMD_TIMESTAMPS},
		{h.ClearOutput, CMD_CLEAR}, {h.HelpMenu, CMD_KEYS}, {h.NoiseSuppressionToggle, CMD_NOISE},
		{h.AGCToggle, CMD_AGC}, {h.PlayFile, CMD_PLAY_FILE}, {h.StopFile, CMD_STOP_FILE},
		{h.PrivateMessage, CMD_PM}, {h.Status, CMD_STATUS},
		{h.MonitorToggle, CMD_MONITOR}, {h.MicTestToggle, CMD_MIC_TEST},
		{h.MonitorVolumeUp, CMD_MONITOR_UP}, {h.MonitorVolumeDown, CMD_MONITOR_DOWN},
		{"Ctrl+1", CMD_GO_SERVERS}, {"Ctrl+2", CMD_GO_TREE}, {"Ctrl+3", CMD_GO_HISTORY}, {"Ctrl+4", CMD_GO_MESSAGE},
	}
	var table []ACCEL
	menu, _, _ := pGetMenu.Call(a.hwnd)
	for _, e := range entries {
		k, err := keys.Parse(e.key)
		if err != nil {
			a.addLine(time.Now(), "A key in the settings file is not understood: "+err.Error(), false)
			continue
		}
		if k.Mods == 0 && !(k.VK >= 0x70 && k.VK <= 0x87) {
			// A plain letter or arrow would stop typing in the message box.
			a.addLine(time.Now(), "The key "+e.key+" needs Ctrl or Alt in the window; it is not used", false)
			continue
		}
		f := uint8(FVIRTKEY)
		if k.Mods&keys.Ctrl != 0 {
			f |= FCONTROL
		}
		if k.Mods&keys.Alt != 0 {
			f |= FALT
		}
		if k.Mods&keys.Shift != 0 {
			f |= FSHIFT
		}
		table = append(table, ACCEL{FVirt: f, Key: k.VK, Cmd: uint16(e.cmd)})
		setMenuKey(menu, e.cmd, k.String())
	}
	if len(table) > 0 {
		a.accel, _, _ = pCreateAcceleratorTableW.Call(uintptr(unsafe.Pointer(&table[0])), uintptr(len(table)))
	}
	setMenuKey(menu, CMD_LOUDER, h.VolumeUp)
	setMenuKey(menu, CMD_QUIETER, h.VolumeDown)
	setMenuKey(menu, CMD_RESET_VOLUME, h.VolumeReset)
	setMenuKey(menu, CMD_MUTE_FOR_ME, h.MuteToggle)
}

// setMenuKey shows a key after a menu item's text, as Windows menus do.
func setMenuKey(menu uintptr, cmd int, key string) {
	buf := make([]uint16, 256)
	n, _, _ := pGetMenuStringW.Call(menu, uintptr(cmd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), MF_BYCOMMAND)
	if n == 0 {
		return
	}
	text := syscall.UTF16ToString(buf)
	if i := strings.Index(text, "\t"); i >= 0 {
		text = text[:i]
	}
	pModifyMenuW.Call(menu, uintptr(cmd), MF_BYCOMMAND|MF_STRING, uintptr(cmd), ptr(text+"\t"+key))
}

func (a *app) registerTalkKey() {
	a.unregisterTalkKey()
	tk := a.s.TalkKey
	if !tk.Enabled {
		return
	}
	k, err := keys.Parse(tk.Key)
	if err != nil {
		a.addLine(time.Now(), "The talk key is not understood: "+err.Error(), true)
		return
	}
	if tk.Hold {
		a.holdKey = k
		h, _, callErr := pSetWindowsHookExW.Call(WH_KEYBOARD_LL, holdHookCallback, moduleHandle(), 0)
		if h == 0 {
			a.addLine(time.Now(), "The hold-to-talk key could not be set up: "+callErr.Error(), true)
			return
		}
		a.hook = h
		return
	}
	mods := uintptr(MOD_NOREPEAT)
	if k.Mods&keys.Ctrl != 0 {
		mods |= MOD_CONTROL
	}
	if k.Mods&keys.Alt != 0 {
		mods |= MOD_ALT
	}
	if k.Mods&keys.Shift != 0 {
		mods |= MOD_SHIFT
	}
	if k.Mods&keys.Win != 0 {
		mods |= MOD_WIN
	}
	r, _, _ := pRegisterHotKey.Call(a.hwnd, hotkeyTalk, mods, uintptr(k.VK))
	if r == 0 {
		a.addLine(time.Now(), "The talk key "+k.String()+" is taken by another program. Choose another in Settings", true)
		return
	}
	a.talkKeyRegistered = true
}

func (a *app) unregisterTalkKey() {
	if a.talkKeyRegistered {
		pUnregisterHotKey.Call(a.hwnd, hotkeyTalk)
		a.talkKeyRegistered = false
	}
	if a.hook != 0 {
		pUnhookWindowsHookEx.Call(a.hook)
		a.hook = 0
	}
	if a.holding {
		a.holding = false
		go a.c.SetTalking(false)
	}
}

func modsHeld(mods int) bool {
	held := func(vk int) bool { return keyDown(vk) }
	return held(VK_CONTROL) == (mods&keys.Ctrl != 0) &&
		held(VK_MENU) == (mods&keys.Alt != 0) &&
		held(VK_SHIFT) == (mods&keys.Shift != 0) &&
		(held(VK_LWIN) || held(VK_RWIN)) == (mods&keys.Win != 0)
}

// holdHookCallback is a low-level keyboard hook: it sees the talk key in
// every program. While the key is held, Barnard talks. The key itself is
// kept from the other program, so it does not type there.
var holdHookCallback = syscall.NewCallback(func(code int32, wparam, lparam uintptr) uintptr {
	a := theApp
	if code == HC_ACTION && a != nil && a.hook != 0 {
		kb := (*KBDLLHOOKSTRUCT)(unsafe.Pointer(lparam))
		if uint16(kb.VkCode) == a.holdKey.VK {
			switch wparam {
			case WM_KEYDOWN, WM_SYSKEYDOWN:
				if a.holding || modsHeld(a.holdKey.Mods) {
					if !a.holding {
						a.holding = true
						postMessage(a.hwnd, msgTalkOn, 0, 0)
					}
					return 1
				}
			case WM_KEYUP, WM_SYSKEYUP:
				if a.holding {
					a.holding = false
					postMessage(a.hwnd, msgTalkOff, 0, 0)
					return 1
				}
			}
		}
	}
	r, _, _ := pCallNextHookEx.Call(0, uintptr(code), wparam, lparam)
	return r
})

func openSoundFile(owner HWND) string {
	buf := make([]uint16, 32768)
	filter := "Sound files (WAV, FLAC, Ogg Vorbis)\x00*.wav;*.flac;*.ogg;*.oga\x00" +
		"All files (other kinds need ffmpeg.exe)\x00*.*\x00\x00"
	f, _ := syscall.UTF16FromString(filter)
	ofn := OPENFILENAMEW{
		StructSize: uint32(unsafe.Sizeof(OPENFILENAMEW{})),
		Owner:      owner,
		Filter:     &f[0],
		File:       &buf[0],
		MaxFile:    uint32(len(buf)),
		Title:      utf16("Play a file in stereo"),
		Flags:      OFN_EXPLORER | OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_HIDEREADONLY | OFN_NOCHANGEDIR,
	}
	if r, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

var _ = filepath.Base
