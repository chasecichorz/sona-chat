package main

// link.go: the control link to the window (-gui-fd N), Barnard's own (gui.go)
// in version 2, and the commands it and the command pipe take.
//
// Commands, one per line:
//
//	say TEXT                 write TEXT to your channel
//	pm SESSION TEXT          write TEXT privately to one person
//	slash TEXT               what /TEXT does in Barnard's message box
//	join CHANNEL             go to a channel (its number, name or path)
//	select SESSION|none      choose the person private messages go to
//	user SESSION KEY         KEY is mute, up, down or reset, as the keys in
//	channel CHANNEL-ID KEY   Barnard's list of channels and people do
//	micvolume up|down|reset  your microphone level
//	remember                 remember transmission state on or off
//	menu [self|server|user SESSION|channel CHANNEL-ID]
//	                         open the actions menu for that
//	menuact ID LABEL         choose a menu item (LABEL must still match)
//	menuclose                the menu was closed
//	prompt TEXT              answer the question an action asked
//	promptcancel             do not answer it
//	refresh                  send everything again
//	micup, micdown, toggle (or talk), mute, deafen, noise, agc, record,
//	file PATH, stop, status, admin TEXT, exit   as in Barnard
//	pm-name NAME TEXT        (new) write privately to a person by name
//	soundvolume PERCENT      (new) the event sounds' volume, 0 for none
//	quality [CHOICE]         (new) the audio quality of what you send: auto,
//	                         highest, high, medium, low, custom KBPS (or just
//	                         KBPS), stereo, mono, packet 10|20|40|60|auto;
//	                         with nothing, says the quality
//	monitor [on|off]         (new) Monitor my audio: hear yourself as you are
//	                         sent; with nothing, on or off in turn
//	monitorvolume up|down|PERCENT   (new) the monitor's volume
//	mictest [on|off]         (new) Test my microphone: hear yourself, nothing
//	                         is sent (also when not connected: -mic-test)
//
// What the engine writes ("t" is the kind), one JSON object per line:
//
//	{"t":"hello","version":2,"engine":...}
//	{"t":"line","text":...,"time":"HH:MM:SS","speak":true}
//	{"t":"state",...}    connected, transmitting, self-mute and the rest;
//	                     "quality" is the audio quality (see qualityState);
//	                     "monitor", "monitor_volume" (percent), "mic_test"
//	{"t":"tree","items":[...]}   channels and people, in Barnard's order
//	{"t":"menu","open":true,"target":...,"items":[...]}   the actions menu
//	{"t":"prompt","label":...,"secret":false}   an action asks for text
//	{"t":"untrusted","fingerprint":...}   the server's certificate is not
//	                     one the system trusts (before the engine stops)
//
// When the window closes its end, the engine leaves the server and stops.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"git.stormux.org/storm/barnard/core"
	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/settings"
)

const protocolVersion = 2

type engine struct {
	c      *core.Core
	s      *settings.Settings
	server settings.SavedServer

	out     chan []byte
	changed chan struct{}
	link    *os.File
	// fifoPath is the command pipe, taken away when the engine stops.
	fifoPath string

	mu        sync.Mutex
	pmSession uint32
	pmSet     bool
	prompt    *question
	menuOpen  bool
	target    core.MenuTarget
	lastState string
	lastTree  string
	lastMenu  string
	quitOnce  sync.Once
	joinOnce  bool
}

type question struct {
	label  string
	secret bool
	answer func(text string, ok bool)
}

func newEngine(s *settings.Settings, server settings.SavedServer) *engine {
	return &engine{s: s, server: server, out: make(chan []byte, 4096), changed: make(chan struct{}, 1)}
}

// ---- what the core tells (core.UI, core.Asker, core.PasswordAsker) ----

func (e *engine) Line(text string, speak bool) {
	e.send(map[string]any{"t": "line", "text": text, "time": time.Now().Format("15:04:05"), "speak": speak})
}

func (e *engine) Changed() {
	select {
	case e.changed <- struct{}{}:
	default:
	}
}

func (e *engine) Ask(label string, secret bool, answer func(string, bool)) {
	e.mu.Lock()
	if e.prompt != nil {
		e.mu.Unlock()
		answer("", false)
		return
	}
	e.prompt = &question{label: label, secret: secret, answer: answer}
	e.mu.Unlock()
	e.send(map[string]any{"t": "prompt", "label": label, "secret": secret})
	e.Line("Admin: "+label, false)
	e.Changed()
}

func (e *engine) AskChannelPassword(channel string, wrong bool, answer func(string)) {
	label := channel + " has a password. Password"
	if wrong {
		label = "That password was wrong. Password for " + channel
	}
	e.Ask(label, true, func(text string, ok bool) {
		if !ok {
			text = ""
		}
		answer(strings.TrimSpace(text))
	})
}

// ---- the link ----

func (e *engine) openLink(fd int, commands chan<- string) error {
	file := os.NewFile(uintptr(fd), "gui")
	if file == nil {
		return fmt.Errorf("-gui-fd %d is not an open file", fd)
	}
	if _, err := file.Stat(); err != nil {
		return fmt.Errorf("-gui-fd %d is not an open file: %v", fd, err)
	}
	e.link = file
	go func() {
		reader := bufio.NewReader(file)
		for {
			line, err := reader.ReadString('\n')
			if line = strings.TrimRight(line, "\r\n"); line != "" {
				commands <- line
			}
			if err != nil {
				// The window is gone: nobody may be left talking unseen.
				commands <- "exit"
				return
			}
		}
	}()
	go func() {
		for data := range e.out {
			if _, err := file.Write(data); err != nil {
				for range e.out {
				}
				return
			}
		}
	}()
	return nil
}

// send never blocks; without a window, lines go to standard output.
func (e *engine) send(msg map[string]any) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	e.sendRaw(data)
}

func (e *engine) sendRaw(data []byte) {
	if e.link == nil {
		var m map[string]any
		if json.Unmarshal(data, &m) == nil && m["t"] == "line" {
			fmt.Println(m["text"])
		}
		return
	}
	select {
	case e.out <- append(append([]byte(nil), data...), '\n'):
	default:
	}
}

func (e *engine) quit(code int, message string) {
	e.quitOnce.Do(func() {
		if message != "" {
			fmt.Fprintln(os.Stderr, message)
		}
		if e.fifoPath != "" {
			os.Remove(e.fifoPath)
		}
		e.c.Close()
		time.Sleep(200 * time.Millisecond)
		os.Exit(code)
	})
}

func (e *engine) joinStart(name string) {
	if !e.c.JoinByName(name) {
		e.Line("There is no channel "+name+" on this server.", true)
		return
	}
	e.Line("Going into "+name, false)
}

// ---- publishing ----

func (e *engine) publishLoop() {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-e.changed:
			time.Sleep(20 * time.Millisecond)
		}
		e.publish(false)
	}
}

func (e *engine) publish(force bool) {
	if data, err := json.Marshal(e.state()); err == nil {
		e.mu.Lock()
		changed := force || string(data) != e.lastState
		e.lastState = string(data)
		e.mu.Unlock()
		if changed {
			e.sendRaw(data)
		}
	}
	if data, err := json.Marshal(map[string]any{"t": "tree", "items": e.tree()}); err == nil {
		e.mu.Lock()
		changed := force || string(data) != e.lastTree
		e.lastTree = string(data)
		e.mu.Unlock()
		if changed {
			e.sendRaw(data)
		}
	}
	e.mu.Lock()
	open := e.menuOpen
	e.mu.Unlock()
	if open {
		e.publishMenu(force)
	}
}

func (e *engine) state() map[string]any {
	snap := e.s.Snapshot()
	c := e.c
	st := map[string]any{
		"t":            "state",
		"server":       e.server.Address(),
		"connected":    c.Connected(),
		"connecting":   c.Connecting(),
		"tx":           c.Transmitting(),
		"noise":        snap.NoiseSuppressionEnabled,
		"agc":          snap.AGCEnabled,
		"remember_tx":  snap.RememberTransmissionState,
		"mic_volume":   int(math.Round(float64(snap.MicVolume) * 100)),
		"recording":    c.Recording(),
		"file":         c.FilePlaying(),
		"status":       c.Status(),
		"microphone":   c.HasMicrophone(),
		"stereo_mic":   c.StereoMicrophone(),
		"sound_volume": int(math.Round(float64(snap.SoundVolume) * 100)),
		"event_sounds": snap.EventSounds,
		// Monitor my audio and Test my microphone (core/monitor.go).
		"monitor":        snap.MonitorAudio,
		"monitor_volume": int(math.Round(float64(c.MonitorVolume()) * 100)),
		"mic_test":       c.MicTesting(),
	}
	st["quality"] = qualityState(c.Quality())
	client := c.Client()
	if client != nil && c.Connected() {
		client.Do(func() {
			self := client.Self
			if self == nil {
				return
			}
			st["name"] = self.Name
			st["session"] = self.Session
			st["self_muted"] = self.SelfMuted
			st["self_deafened"] = self.SelfDeafened
			if self.Channel != nil {
				st["channel"] = self.Channel.Name
				st["channel_id"] = self.Channel.ID
			}
		})
	}
	e.mu.Lock()
	if e.pmSet {
		if name := c.UserName(e.pmSession); name != "" {
			st["pm_session"] = e.pmSession
			st["pm_name"] = name
		} else {
			e.pmSet = false
		}
	}
	if e.prompt != nil {
		st["prompt"] = e.prompt.label
	}
	e.mu.Unlock()
	return st
}

// qualityState is the audio quality for the window: the choice and its
// words, what the encoder is given (kbps, the packet length), the server's
// limit, and the encoder's own last bitrate (0 before anything was sent).
func qualityState(i core.QualityInfo) map[string]any {
	q := map[string]any{
		"choice":           i.Quality.Choice,
		"custom_kbps":      i.Quality.CustomKbps,
		"mono":             i.Quality.Mono,
		"packet_ms_set":    i.Quality.IntervalMs,
		"packet_ms":        int(i.Interval / time.Millisecond),
		"bitrate":          i.Bitrate,
		"data_bytes":       i.DataBytes,
		"server_bitrate":   i.ServerBitrate,
		"server_max":       i.ServerMax,
		"limited":          i.Limited,
		"packet_later":     i.IntervalLater,
		"encoder_bitrate":  i.EncoderBitrate,
		"encoder_channels": i.EncoderChannels,
		"text":             i.Text(),
	}
	return q
}

// tree lists the channels and the people in them in Barnard's order: in
// each channel its people by name, then its channels by name.
func (e *engine) tree() []map[string]any {
	items := []map[string]any{}
	client := e.c.Client()
	if client == nil || !e.c.Connected() {
		return items
	}
	type chanInfo struct {
		ch    *gumble.Channel
		depth int
	}
	var order []chanInfo
	var users = map[uint32][]*gumble.User{}
	var selfSession uint32
	haveSelf := false
	client.Do(func() {
		root := client.Channels[0]
		if root == nil {
			return
		}
		if client.Self != nil {
			selfSession, haveSelf = client.Self.Session, true
		}
		var walk func(ch *gumble.Channel, depth int)
		walk = func(ch *gumble.Channel, depth int) {
			order = append(order, chanInfo{ch, depth})
			list := make([]*gumble.User, 0, len(ch.Users))
			for _, u := range ch.Users {
				list = append(list, u)
			}
			sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
			users[ch.ID] = list
			children := make([]*gumble.Channel, 0, len(ch.Children))
			for _, child := range ch.Children {
				children = append(children, child)
			}
			sort.Slice(children, func(i, j int) bool { return children[i].Name < children[j].Name })
			for _, child := range children {
				walk(child, depth+1)
			}
		}
		walk(root, 0)
	})
	recording := e.c.Recording()
	for _, ci := range order {
		ch := ci.ch
		items = append(items, map[string]any{
			"kind": "channel", "id": ch.ID, "name": ch.Name, "depth": ci.depth,
			"muted": e.c.ChannelMutedForMe(ch.ID), "users": len(users[ch.ID]),
		})
		for _, u := range users[ch.ID] {
			self := haveSelf && u.Session == selfSession
			items = append(items, map[string]any{
				"kind": "user", "session": u.Session, "name": u.Name, "depth": ci.depth + 1,
				"channel_id": ch.ID, "self": self, "volume": core.VolumePercent(u),
				"local_muted": u.LocallyMuted(), "muted": u.Muted, "deafened": u.Deafened,
				"self_muted": u.SelfMuted, "self_deafened": u.SelfDeafened,
				"suppressed": u.Suppressed, "priority": u.PrioritySpeaker,
				"recording": u.Recording || (self && recording), "registered": u.IsRegistered(),
			})
		}
	}
	return items
}

// ---- the actions menu ----

func menuJSON(items []core.MenuItem, prefix string, actions map[string]core.MenuItem) []map[string]any {
	out := []map[string]any{}
	for i, it := range items {
		id := prefix + strconv.Itoa(i)
		node := map[string]any{"id": id, "label": it.Label}
		if it.Action != nil {
			node["action"] = true
			actions[id] = it
		}
		if len(it.Children) > 0 {
			node["children"] = menuJSON(it.Children, id+".", actions)
		}
		out = append(out, node)
	}
	return out
}

func (e *engine) menu() ([]map[string]any, map[string]core.MenuItem, string) {
	e.mu.Lock()
	t := e.target
	e.mu.Unlock()
	actions := map[string]core.MenuItem{}
	return menuJSON(e.c.ActionMenu(t), "", actions), actions, e.c.MenuTargetName(t)
}

func (e *engine) publishMenu(force bool) {
	items, _, target := e.menu()
	data, err := json.Marshal(map[string]any{"t": "menu", "open": true, "target": target, "items": items})
	if err != nil {
		return
	}
	e.mu.Lock()
	changed := force || string(data) != e.lastMenu
	e.lastMenu = string(data)
	e.mu.Unlock()
	if changed {
		e.sendRaw(data)
	}
}

func (e *engine) closedMenu() {
	e.send(map[string]any{"t": "menu", "open": false})
}

// ---- commands ----

func parseID(text string) (uint32, bool) {
	n, err := strconv.ParseUint(strings.TrimSpace(text), 10, 32)
	return uint32(n), err == nil
}

// handle runs one command; it returns true for exit.
func (e *engine) handle(line string) bool {
	line = strings.TrimSpace(line)
	cmd, args, _ := strings.Cut(line, " ")
	c := e.c
	connected := func() bool {
		if !c.Connected() {
			e.Line("Not connected", true)
			return false
		}
		return true
	}
	switch cmd {
	case "":
	case "exit", "quit":
		return true
	case "say":
		if strings.TrimSpace(args) != "" && connected() {
			c.SendChat(args)
		}
	case "pm":
		session, text, _ := strings.Cut(args, " ")
		if id, ok := parseID(session); ok && connected() {
			if c.UserName(id) == "" {
				e.Line("That person is no longer here; the message was not sent", true)
			} else if strings.TrimSpace(text) != "" {
				c.SendPrivate(id, text)
			}
		}
	case "pm-name":
		name, text, _ := strings.Cut(args, " ")
		if id, ok := c.UserByName(name); ok {
			c.SendPrivate(id, text)
		} else {
			e.Line("No one called "+name+" is here", true)
		}
	case "slash":
		text := strings.TrimPrefix(strings.TrimSpace(args), "/")
		if text == "" {
			return false
		}
		name, _, _ := strings.Cut(text, " ")
		if !slashCommands[name] {
			e.Line("Unknown command: /"+name, true)
			return false
		}
		return e.handle(text)
	case "join":
		if !connected() {
			return false
		}
		if id, ok := parseID(args); ok {
			c.Join(id)
		} else if !c.JoinByName(args) {
			e.Line("That channel is no longer there", true)
			return false
		}
		e.mu.Lock()
		e.pmSet = false
		e.mu.Unlock()
	case "select":
		e.mu.Lock()
		if id, ok := parseID(args); ok && c.UserName(id) != "" {
			e.pmSession, e.pmSet = id, true
		} else {
			e.pmSet = false
		}
		e.mu.Unlock()
		e.Changed()
	case "user":
		session, key, _ := strings.Cut(strings.TrimSpace(args), " ")
		id, ok := parseID(session)
		if !ok || !connected() {
			return false
		}
		if c.UserName(id) == "" {
			e.Line("That person is no longer here", true)
			return false
		}
		e.listKey([]uint32{id}, key, func() { c.ToggleMuteUser(id) })
	case "channel":
		idText, key, _ := strings.Cut(strings.TrimSpace(args), " ")
		id, ok := parseID(idText)
		if !ok || !connected() {
			return false
		}
		e.listKey(c.ChannelSessions(id), key, func() { c.ToggleMuteChannel(id) })
	case "micvolume":
		v := e.s.Snapshot().MicVolume
		switch strings.TrimSpace(args) {
		case "up":
			v = c.SetMicVolume(v + 0.1)
		case "down":
			v = c.SetMicVolume(v - 0.1)
		case "reset":
			v = c.SetMicVolume(1)
		default:
			e.Line("micvolume takes up, down or reset", true)
			return false
		}
		e.Line(fmt.Sprintf("Settings: microphone level %.0f percent", v*100), true)
	case "remember":
		c.ToggleRememberTransmission()
	case "soundvolume":
		n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(args, "%")))
		if err != nil || n < 0 || n > 100 {
			e.Line("soundvolume takes a percentage, 0 to 100", true)
			return false
		}
		_ = e.s.Update(func(s *settings.Settings) {
			s.SoundVolume = float32(n) / 100
			s.EventSounds = n > 0
		})
		c.ApplySettings()
	case "quality":
		c.QualityCommand(args)
	case "monitor":
		switch strings.TrimSpace(args) {
		case "":
			c.ToggleMonitor()
		case "on":
			c.SetMonitor(true)
		case "off":
			c.SetMonitor(false)
		default:
			e.Line("monitor takes on or off, or nothing to turn it on or off", true)
		}
	case "monitorvolume":
		switch a := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(args), "%")); a {
		case "up":
			c.ChangeMonitorVolume(0.1)
		case "down":
			c.ChangeMonitorVolume(-0.1)
		default:
			n, err := strconv.Atoi(a)
			if err != nil || n < 0 || n > 100 {
				e.Line("monitorvolume takes up, down or a percentage, 0 to 100", true)
				return false
			}
			v := c.SetMonitorVolume(float32(n) / 100)
			e.Line(fmt.Sprintf("Monitor volume %d percent", int(math.Round(float64(v)*100))), true)
		}
	case "mictest":
		switch strings.TrimSpace(args) {
		case "":
			c.ToggleMicTest()
		case "on":
			c.SetMicTest(true)
		case "off":
			c.SetMicTest(false)
		default:
			e.Line("mictest takes on or off, or nothing to turn it on or off", true)
		}
	case "menu":
		e.openMenu(args)
	case "menuact":
		id, label, _ := strings.Cut(strings.TrimSpace(args), " ")
		e.mu.Lock()
		open := e.menuOpen
		e.mu.Unlock()
		if !open || !c.Connected() {
			e.Line("Admin: the actions menu is not open", true)
			return false
		}
		_, actions, _ := e.menu()
		item, ok := actions[id]
		if !ok || (label != "" && item.Label != label) {
			e.Line("Admin: the menu changed; choose again", true)
		} else {
			item.Action()
		}
		e.publishMenu(true)
	case "menuclose":
		e.mu.Lock()
		e.menuOpen = false
		e.lastMenu = ""
		e.mu.Unlock()
	case "prompt", "promptcancel":
		e.mu.Lock()
		q := e.prompt
		e.prompt = nil
		e.mu.Unlock()
		if q == nil {
			if cmd == "prompt" {
				e.Line("Admin: no question is waiting for an answer", true)
			}
			return false
		}
		q.answer(args, cmd == "prompt")
		e.Changed()
	case "refresh":
		e.publish(true)
	case "micup":
		c.SetTalking(true)
	case "micdown":
		c.SetTalking(false)
	case "toggle", "talk":
		c.ToggleTalking()
	case "mute":
		c.ToggleSelfMute()
	case "deafen":
		c.ToggleSelfDeafen()
	case "noise":
		c.ToggleNoiseSuppression()
	case "agc":
		c.ToggleAGC()
	case "record":
		c.ToggleRecording()
	case "file":
		if strings.TrimSpace(args) == "" {
			e.Line("file needs the path of a sound file", true)
		} else {
			c.PlayFile(strings.TrimSpace(args))
		}
	case "stop":
		c.StopFile()
	case "status":
		c.SayStatus()
	case "admin":
		if strings.TrimSpace(args) == "" || strings.TrimSpace(args) == "menu" {
			e.openMenu("self")
		} else {
			c.AdminCommand(args)
		}
	default:
		e.Line("Unknown command: "+cmd, true)
	}
	e.Changed()
	return false
}

// slashCommands are what /NAME does in the message box, as in Barnard.
var slashCommands = map[string]bool{
	"micup": true, "micdown": true, "toggle": true, "talk": true, "mute": true, "deafen": true,
	"exit": true, "status": true, "noise": true, "agc": true, "file": true, "stop": true,
	"record": true, "admin": true, "join": true, "quality": true,
	"monitor": true, "monitorvolume": true, "mictest": true,
}

func (e *engine) listKey(sessions []uint32, key string, mute func()) {
	c := e.c
	switch strings.TrimSpace(key) {
	case "mute":
		mute()
	case "up", "down":
		change := float32(0.1)
		if strings.TrimSpace(key) == "down" {
			change = -0.1
		}
		if level := c.ChangeVolume(sessions, change); level >= 0 {
			e.Line(fmt.Sprintf("Volume %d percent", level), false)
		}
	case "reset":
		c.ResetVolume(sessions)
		e.Line("Normal volume", false)
	default:
		e.Line("Unknown list action: "+key, true)
	}
}

func (e *engine) openMenu(args string) {
	c := e.c
	client := c.Client()
	if client == nil || !c.Connected() {
		e.Line("Admin: not connected", true)
		e.closedMenu()
		return
	}
	kind, token, _ := strings.Cut(strings.TrimSpace(args), " ")
	t := core.MenuTarget{}
	switch kind {
	case "user":
		id, ok := parseID(token)
		if !ok || c.UserName(id) == "" {
			e.Line("That person is no longer here", true)
			e.closedMenu()
			return
		}
		t.User, t.HasUser = id, true
	case "self", "":
		if id, ok := c.SelfChannel(); ok {
			t.Channel, t.HasChannel = id, true
		}
		var session uint32
		have := false
		client.Do(func() {
			if client.Self != nil {
				session, have = client.Self.Session, true
			}
		})
		if have && kind == "self" {
			t = core.MenuTarget{User: session, HasUser: true}
		}
	case "channel":
		id, ok := parseID(token)
		if !ok {
			e.Line("That channel is no longer there", true)
			e.closedMenu()
			return
		}
		t.Channel, t.HasChannel = id, true
	case "server":
	}
	e.mu.Lock()
	e.target = t
	e.menuOpen = true
	e.mu.Unlock()
	c.RequestMenuPermissions(t)
	e.publishMenu(true)
}
