//go:build windows

package main

import (
	"fmt"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"git.stormux.org/storm/barnard/core"
	"git.stormux.org/storm/barnard/gumble/go-openal/openal"
	"git.stormux.org/storm/barnard/gumble/gumbleutil"
	"git.stormux.org/storm/barnard/keys"
	"git.stormux.org/storm/barnard/settings"
)

// Modal dialogs run one at a time on the window's thread, so each keeps
// its state in a variable of its own while it is open.

func dialogBox(owner HWND, id int, proc uintptr) int {
	r, _, _ := pDialogBoxParamW.Call(moduleHandle(), uintptr(id), owner, proc, 0)
	return int(int32(r))
}

func endDialog(h HWND, result int) { pEndDialog.Call(h, uintptr(result)) }

// openDialogs lets the automation script see dialogs that are open.
var openDialog HWND

// ---- server ----

var serverEdit struct {
	server *settings.SavedServer
	title  string
	ok     bool
}

func serverDialog(owner HWND, s *settings.SavedServer, title string) bool {
	serverEdit.server, serverEdit.title, serverEdit.ok = s, title, false
	dialogBox(owner, IDD_SERVER, serverProcCallback)
	return serverEdit.ok
}

var serverProcCallback = syscall.NewCallback(func(h HWND, msg uint32, wparam, lparam uintptr) uintptr {
	s := serverEdit.server
	switch msg {
	case WM_INITDIALOG:
		openDialog = h
		setText(h, serverEdit.title)
		setText(dlgItem(h, IDC_SRV_NAME), s.Name)
		setText(dlgItem(h, IDC_SRV_HOST), s.Host)
		port := s.Port
		if port == 0 {
			port = 64738
		}
		setText(dlgItem(h, IDC_SRV_PORT), strconv.Itoa(port))
		setText(dlgItem(h, IDC_SRV_USER), s.Username)
		setText(dlgItem(h, IDC_SRV_PASSWORD), s.Password)
		return 1 // focus on the first box
	case WM_COMMAND:
		switch loword(wparam) {
		case IDOK:
			host := strings.TrimSpace(getText(dlgItem(h, IDC_SRV_HOST)))
			host = strings.TrimPrefix(strings.TrimPrefix(host, "mumble://"), "//")
			if i := strings.IndexAny(host, "/?"); i >= 0 {
				host = host[:i]
			}
			if host == "" {
				messageBox(h, "Type the server's address, for example sonalinux.com.", "Server", MB_OK|MB_ICONWARNING)
				focusControl(h, dlgItem(h, IDC_SRV_HOST))
				return 1
			}
			port, err := strconv.Atoi(strings.TrimSpace(getText(dlgItem(h, IDC_SRV_PORT))))
			if err != nil || port < 1 || port > 65535 {
				messageBox(h, "The port is a number from 1 to 65535. Mumble's usual port is 64738.", "Server", MB_OK|MB_ICONWARNING)
				focusControl(h, dlgItem(h, IDC_SRV_PORT))
				return 1
			}
			name := strings.TrimSpace(getText(dlgItem(h, IDC_SRV_NAME)))
			if name == "" {
				name = host
			}
			s.Name, s.Host, s.Port = name, host, port
			s.Username = strings.TrimSpace(getText(dlgItem(h, IDC_SRV_USER)))
			s.Password = getText(dlgItem(h, IDC_SRV_PASSWORD))
			serverEdit.ok = true
			openDialog = 0
			endDialog(h, IDOK)
		case IDCANCEL:
			openDialog = 0
			endDialog(h, IDCANCEL)
		}
		return 1
	}
	return 0
})

// ---- private message ----

var messageEdit struct {
	to   string
	text string
	ok   bool
	// For askText: its own title, label and button, and hidden typing.
	title, label, button string
	secret               bool
}

func messageDialog(owner HWND, to string) (string, bool) {
	messageEdit.to, messageEdit.text, messageEdit.ok = to, "", false
	messageEdit.title, messageEdit.label, messageEdit.button, messageEdit.secret = "", "", "", false
	dialogBox(owner, IDD_MESSAGE, messageProcCallback)
	return messageEdit.text, messageEdit.ok && strings.TrimSpace(messageEdit.text) != ""
}

// askText asks for one line of text in the message dialog: a channel
// position, or a password (secret: typed hidden, which screen readers say
// as protected).
func askText(owner HWND, title, label, button string, secret bool) (string, bool) {
	messageEdit.to, messageEdit.text, messageEdit.ok = "", "", false
	messageEdit.title, messageEdit.label, messageEdit.button, messageEdit.secret = title, label, button, secret
	dialogBox(owner, IDD_MESSAGE, messageProcCallback)
	return messageEdit.text, messageEdit.ok && strings.TrimSpace(messageEdit.text) != ""
}

var messageProcCallback = syscall.NewCallback(func(h HWND, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case WM_INITDIALOG:
		openDialog = h
		if messageEdit.title != "" {
			setText(h, messageEdit.title)
			setText(dlgItem(h, IDC_MSG_LABEL), messageEdit.label)
			setText(dlgItem(h, IDOK), messageEdit.button)
			if messageEdit.secret {
				sendMessage(dlgItem(h, IDC_MSG_TEXT), EM_SETPASSWORDCHAR, uintptr('*'), 0)
			}
		} else {
			setText(h, "Private message to "+messageEdit.to)
			setText(dlgItem(h, IDC_MSG_LABEL), "&Message to "+messageEdit.to)
		}
		sendMessage(dlgItem(h, IDC_MSG_TEXT), EM_SETLIMITTEXT, 5000, 0)
		return 1
	case WM_COMMAND:
		switch loword(wparam) {
		case IDOK:
			messageEdit.text = getText(dlgItem(h, IDC_MSG_TEXT))
			messageEdit.ok = true
			openDialog = 0
			endDialog(h, IDOK)
		case IDCANCEL:
			openDialog = 0
			endDialog(h, IDCANCEL)
		}
		return 1
	}
	return 0
})

// ---- text (help, about) ----

var textShown struct{ title, body string }

func textDialog(owner HWND, title, body string) {
	textShown.title, textShown.body = title, body
	dialogBox(owner, IDD_TEXT, textProcCallback)
}

var textProcCallback = syscall.NewCallback(func(h HWND, msg uint32, wparam, lparam uintptr) uintptr {
	switch msg {
	case WM_INITDIALOG:
		openDialog = h
		setText(h, textShown.title)
		setText(dlgItem(h, IDC_TEXT_LABEL), textShown.title)
		body := dlgItem(h, IDC_TEXT_BODY)
		subclass(body, historySubclass, 3)
		setText(body, textShown.body)
		focusControl(h, body)
		sendMessage(body, EM_SETSEL, 0, 0)
		return 0
	case WM_COMMAND:
		switch loword(wparam) {
		case IDOK, IDCANCEL:
			openDialog = 0
			endDialog(h, IDCANCEL)
		}
		return 1
	}
	return 0
})

// ---- settings ----

var settingsEdit struct {
	inputs, outputs []string
	formats         []string
	changedDevices  bool
	ok              bool
	// focusDevices opens the dialog on the microphone choice (Audio menu,
	// Sound devices).
	focusDevices bool
	// focusQuality opens it on the audio quality (Audio menu, Audio
	// quality); quality is what was chosen, and qualityChanged whether it
	// differs from before.
	focusQuality   bool
	quality        gumbleutil.Quality
	qualityChanged bool
	// Monitor my audio and its volume, as chosen.
	monitor       bool
	monitorVolume float32
}

// The packet lengths in the Audio packet length box: 0 is automatic.
var packetChoices = []int{0, 10, 20, 40, 60}

func indexOf[T comparable](list []T, v T) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return 0
}

// deviceLists returns OpenAL's microphones and outputs, without the
// "OpenAL Soft on " that OpenAL puts before every name.
func deviceLists() (inputs, outputs []string) {
	inputs = openal.GetStrings(openal.CaptureDeviceSpecifier)
	outputs = openal.GetStrings(openal.AllDevicesSpecifier)
	if len(outputs) == 0 {
		outputs = openal.GetStrings(openal.DeviceSpecifier)
	}
	return
}

func deviceLabel(name string) string { return strings.TrimPrefix(name, "OpenAL Soft on ") }

func fillCombo(h HWND, first string, items []string, current string) {
	sendMessage(h, CB_RESETCONTENT, 0, 0)
	sendMessage(h, CB_ADDSTRING, 0, ptr(first))
	sel := 0
	for i, it := range items {
		sendMessage(h, CB_ADDSTRING, 0, ptr(deviceLabel(it)))
		if it == current {
			sel = i + 1
		}
	}
	if current != "" && sel == 0 {
		// A device that is not plugged in now stays chosen.
		sendMessage(h, CB_ADDSTRING, 0, ptr(deviceLabel(current)+" (not found now)"))
		sel = len(items) + 1
	}
	sendMessage(h, CB_SETCURSEL, uintptr(sel), 0)
}

func comboIndex(h HWND) int { return int(int32(sendMessage(h, CB_GETCURSEL, 0, 0))) }

// devicesDialog is Audio, Sound devices: the settings, with the focus on
// the choice of microphone, and the speakers or headphones after it.
func (a *app) devicesDialog() {
	settingsEdit.focusDevices = true
	defer func() { settingsEdit.focusDevices = false }()
	a.settingsDialog()
}

// qualityDialog is Audio, Audio quality: the settings, with the focus on
// the audio quality and the choices after it.
func (a *app) qualityDialog() {
	settingsEdit.focusQuality = true
	defer func() { settingsEdit.focusQuality = false }()
	a.settingsDialog()
}

func (a *app) settingsDialog() {
	settingsEdit.inputs, settingsEdit.outputs = deviceLists()
	settingsEdit.formats = []string{"wav", "flac", "opus"}
	settingsEdit.ok, settingsEdit.changedDevices, settingsEdit.qualityChanged = false, false, false
	dialogBox(a.hwnd, IDD_SETTINGS, settingsProcCallback)
	if !settingsEdit.ok {
		return
	}
	if settingsEdit.qualityChanged {
		// Saved, and used at once while connected; the history says how.
		if _, err := a.c.SetQuality(settingsEdit.quality); err != nil {
			a.addLine(time.Now(), "Could not save the audio quality: "+err.Error(), true)
		}
	}
	a.c.ApplySettings()
	if settingsEdit.monitorVolume != a.c.MonitorVolume() {
		a.c.SetMonitorVolume(settingsEdit.monitorVolume)
	}
	if settingsEdit.monitor != a.c.Monitoring() {
		// Says "Monitor my audio on" or "off", as the key does.
		a.c.SetMonitor(settingsEdit.monitor)
	}
	a.registerTalkKey()
	a.refresh()
	a.addLine(time.Now(), "Settings saved", true)
	if settingsEdit.changedDevices && (a.c.Connected() || a.c.Connecting()) {
		server := a.c.Server()
		a.addLine(time.Now(), "Connecting again, to use the new sound devices", true)
		a.connectTo(server, nil)
	}
}

func percentText(v float32) string { return strconv.Itoa(int(v*100 + 0.5)) }

func readPercent(h HWND, id int) (float32, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(getText(dlgItem(h, id))))
	if err != nil || n < 0 || n > 100 {
		return 0, false
	}
	return float32(n) / 100, true
}

func hotkeyWord(k keys.Key) uintptr {
	mods := 0
	if k.Mods&keys.Ctrl != 0 {
		mods |= HOTKEYF_CONTROL
	}
	if k.Mods&keys.Alt != 0 {
		mods |= HOTKEYF_ALT
	}
	if k.Mods&keys.Shift != 0 {
		mods |= HOTKEYF_SHIFT
	}
	return uintptr(k.VK&0xFF) | uintptr(mods)<<8
}

func hotkeyFromWord(w uintptr) keys.Key {
	k := keys.Key{VK: uint16(w & 0xFF)}
	mods := (w >> 8) & 0xFF
	if mods&HOTKEYF_CONTROL != 0 {
		k.Mods |= keys.Ctrl
	}
	if mods&HOTKEYF_ALT != 0 {
		k.Mods |= keys.Alt
	}
	if mods&HOTKEYF_SHIFT != 0 {
		k.Mods |= keys.Shift
	}
	return k
}

var settingsProcCallback = syscall.NewCallback(func(h HWND, msg uint32, wparam, lparam uintptr) uintptr {
	a := theApp
	s := a.s
	switch msg {
	case WM_INITDIALOG:
		openDialog = h
		setText(dlgItem(h, IDC_SET_NAME), s.Username)
		fillCombo(dlgItem(h, IDC_SET_INPUT), "The Windows default microphone", settingsEdit.inputs, s.InputDevice)
		fillCombo(dlgItem(h, IDC_SET_OUTPUT), "The Windows default speakers or headphones", settingsEdit.outputs, s.OutputDevice)
		setText(dlgItem(h, IDC_SET_MICVOL), percentText(s.MicVolume))
		setChecked(h, IDC_SET_SOUNDS, s.EventSounds)
		setText(dlgItem(h, IDC_SET_SOUNDVOL), percentText(s.SoundVolume))
		setChecked(h, IDC_SET_SPEAK, s.SpeakEvents)
		setChecked(h, IDC_SET_NOISE, s.NoiseSuppressionEnabled)
		setChecked(h, IDC_SET_AGC, s.AGCEnabled)
		setChecked(h, IDC_SET_REMEMBER, s.RememberTransmissionState)
		setChecked(h, IDC_SET_MONITOR, s.MonitorAudio)
		setText(dlgItem(h, IDC_SET_MONITORVOL), percentText(s.MonitorVolume))
		setText(dlgItem(h, IDC_SET_RECDIR), s.RecordingDirectory)
		fmtBox := dlgItem(h, IDC_SET_RECFMT)
		sendMessage(fmtBox, CB_ADDSTRING, 0, ptr("WAV"))
		sendMessage(fmtBox, CB_ADDSTRING, 0, ptr("FLAC, needs ffmpeg.exe"))
		sendMessage(fmtBox, CB_ADDSTRING, 0, ptr("Opus, needs ffmpeg.exe"))
		sel := 0
		for i, f := range settingsEdit.formats {
			if strings.EqualFold(f, s.RecordingFormat) {
				sel = i
			}
		}
		sendMessage(fmtBox, CB_SETCURSEL, uintptr(sel), 0)
		setChecked(h, IDC_SET_TALKON, s.TalkKey.Enabled)
		if k, err := keys.Parse(s.TalkKey.Key); err == nil {
			sendMessage(dlgItem(h, IDC_SET_TALKKEY), HKM_SETHOTKEY, hotkeyWord(k), 0)
		}
		if s.TalkKey.Hold {
			pCheckRadioButton.Call(h, IDC_SET_TOGGLE, IDC_SET_HOLD, IDC_SET_HOLD)
		} else {
			pCheckRadioButton.Call(h, IDC_SET_TOGGLE, IDC_SET_HOLD, IDC_SET_TOGGLE)
		}
		q := core.QualityOf(s.Data)
		qualityBox := dlgItem(h, IDC_SET_QUALITY)
		for _, c := range gumbleutil.QualityChoices {
			sendMessage(qualityBox, CB_ADDSTRING, 0, ptr(gumbleutil.ChoiceLabel(c)))
		}
		sendMessage(qualityBox, CB_SETCURSEL, uintptr(indexOf(gumbleutil.QualityChoices, q.Choice)), 0)
		kbps := q.CustomKbps
		if kbps <= 0 {
			kbps = 64
		}
		setText(dlgItem(h, IDC_SET_KBPS), strconv.Itoa(kbps))
		channelBox := dlgItem(h, IDC_SET_CHANNELS)
		sendMessage(channelBox, CB_ADDSTRING, 0, ptr("Stereo, when the microphone or the file is stereo"))
		sendMessage(channelBox, CB_ADDSTRING, 0, ptr("Mono, one channel, a little less data"))
		if q.Mono {
			sendMessage(channelBox, CB_SETCURSEL, 1, 0)
		} else {
			sendMessage(channelBox, CB_SETCURSEL, 0, 0)
		}
		packetBox := dlgItem(h, IDC_SET_PACKET)
		for _, ms := range packetChoices {
			sendMessage(packetBox, CB_ADDSTRING, 0, ptr(gumbleutil.IntervalLabel(ms)))
		}
		sendMessage(packetBox, CB_SETCURSEL, uintptr(indexOf(packetChoices, q.IntervalMs)), 0)
		if settingsEdit.focusDevices {
			setText(h, "Settings: sound devices")
			focusControl(h, dlgItem(h, IDC_SET_INPUT))
			return 0
		}
		if settingsEdit.focusQuality {
			setText(h, "Settings: audio quality")
			focusControl(h, qualityBox)
			return 0
		}
		return 1
	case WM_COMMAND:
		switch loword(wparam) {
		case IDOK:
			micVol, ok1 := readPercent(h, IDC_SET_MICVOL)
			soundVol, ok2 := readPercent(h, IDC_SET_SOUNDVOL)
			monitorVol, ok3 := readPercent(h, IDC_SET_MONITORVOL)
			if !ok1 || !ok2 || !ok3 {
				messageBox(h, "A volume is a number from 0 to 100.", "Settings", MB_OK|MB_ICONWARNING)
				id := IDC_SET_MICVOL
				if ok1 && !ok2 {
					id = IDC_SET_SOUNDVOL
				} else if ok1 {
					id = IDC_SET_MONITORVOL
				}
				focusControl(h, dlgItem(h, id))
				return 1
			}
			settingsEdit.monitor = isChecked(h, IDC_SET_MONITOR)
			settingsEdit.monitorVolume = monitorVol
			name := strings.TrimSpace(getText(dlgItem(h, IDC_SET_NAME)))
			if name == "" || strings.ContainsAny(name, ",/\\\"") {
				messageBox(h, "Type a name. Mumble names cannot have commas, slashes or quotes.", "Settings", MB_OK|MB_ICONWARNING)
				focusControl(h, dlgItem(h, IDC_SET_NAME))
				return 1
			}
			pick := func(id int, list []string, current string) string {
				i := comboIndex(dlgItem(h, id))
				switch {
				case i <= 0:
					return ""
				case i <= len(list):
					return list[i-1]
				default:
					return current // the one not found now
				}
			}
			input := pick(IDC_SET_INPUT, settingsEdit.inputs, s.InputDevice)
			output := pick(IDC_SET_OUTPUT, settingsEdit.outputs, s.OutputDevice)
			talk := hotkeyFromWord(sendMessage(dlgItem(h, IDC_SET_TALKKEY), HKM_GETHOTKEY, 0, 0))
			talkOn := isChecked(h, IDC_SET_TALKON)
			if talkOn && talk.VK == 0 {
				messageBox(h, "Press the talk key you want in the talk key box, or turn the talk key off.", "Settings", MB_OK|MB_ICONWARNING)
				focusControl(h, dlgItem(h, IDC_SET_TALKKEY))
				return 1
			}
			q := core.QualityOf(s.Data)
			before := q
			q.Choice = gumbleutil.QualityChoices[max(0, comboIndex(dlgItem(h, IDC_SET_QUALITY)))]
			kbps, err := strconv.Atoi(strings.TrimSpace(getText(dlgItem(h, IDC_SET_KBPS))))
			if q.Choice == gumbleutil.QualityCustom && (err != nil || kbps < 8 || kbps > 510) {
				messageBox(h, "A custom bitrate is a number of kilobits from 8 to 510.", "Settings", MB_OK|MB_ICONWARNING)
				focusControl(h, dlgItem(h, IDC_SET_KBPS))
				return 1
			}
			if err == nil && kbps >= 8 && kbps <= 510 {
				q.CustomKbps = kbps
			}
			q.Mono = comboIndex(dlgItem(h, IDC_SET_CHANNELS)) == 1
			q.IntervalMs = packetChoices[max(0, comboIndex(dlgItem(h, IDC_SET_PACKET)))]
			settingsEdit.quality = q
			settingsEdit.qualityChanged = q != before
			format := settingsEdit.formats[max(0, comboIndex(dlgItem(h, IDC_SET_RECFMT)))]
			settingsEdit.changedDevices = input != s.InputDevice || output != s.OutputDevice
			_ = s.Update(func(s *settings.Settings) {
				s.Username = name
				s.InputDevice, s.OutputDevice = input, output
				s.MicVolume, s.SoundVolume = micVol, soundVol
				s.EventSounds = isChecked(h, IDC_SET_SOUNDS)
				s.SpeakEvents = isChecked(h, IDC_SET_SPEAK)
				s.NoiseSuppressionEnabled = isChecked(h, IDC_SET_NOISE)
				s.AGCEnabled = isChecked(h, IDC_SET_AGC)
				s.RememberTransmissionState = isChecked(h, IDC_SET_REMEMBER)
				s.RecordingDirectory = strings.TrimSpace(getText(dlgItem(h, IDC_SET_RECDIR)))
				s.RecordingFormat = format
				s.TalkKey.Enabled = talkOn
				if talk.VK != 0 {
					s.TalkKey.Key = talk.String()
				}
				s.TalkKey.Hold = isChecked(h, IDC_SET_HOLD)
			})
			settingsEdit.ok = true
			openDialog = 0
			endDialog(h, IDOK)
		case IDCANCEL:
			openDialog = 0
			endDialog(h, IDCANCEL)
		}
		return 1
	}
	return 0
})

var _ = fmt.Sprintf
var _ = unsafe.Pointer(nil)
