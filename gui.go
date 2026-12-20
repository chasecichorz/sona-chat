package main

// gui.go: Sona's control link, for a window made for screen readers
// (sona-barnard). Started with --gui-fd N, Barnard reads commands from file
// descriptor N, one per line, and writes what happens to it there, as one
// JSON object per line. Barnard still does everything itself: the
// connection, the sound, its settings (~/.barnard.toml, including the
// remembered transmission state) and its menus. The terminal screen is
// still drawn, on a terminal the window keeps hidden.
//
// Commands are those of --fifo (micup, micdown, toggle, mute, deafen,
// noise, agc, record, file, stop, status, admin, exit), and:
//
//	say TEXT                 write TEXT to your channel
//	pm SESSION TEXT          write TEXT privately to one person
//	slash TEXT               what /TEXT does in Barnard's message box
//	join CHANNEL-ID          go to a channel
//	select SESSION|none      choose the person private messages go to
//	user SESSION KEY         KEY is mute, up, down or reset, as the keys in
//	channel CHANNEL-ID KEY   Barnard's user and channel list do
//	micvolume up|down|reset  your microphone level
//	remember                 remember transmission state on or off
//	menu [self|server|user SESSION|channel CHANNEL-ID]
//	                         open Barnard's actions menu (F10) for that
//	menuact ID LABEL         choose a menu item (LABEL must still match)
//	menuclose                the menu was closed
//	prompt TEXT              answer the question an action asked
//	promptcancel             do not answer it
//	refresh                  send everything again
//
// What Barnard writes ("t" is the kind):
//
//	{"t":"hello","version":1}
//	{"t":"line","text":...,"time":"HH:MM:SS"}     every line of its log
//	{"t":"event","event":...,"who":...,"what":...} what notifycommand gets
//	{"t":"state",...}    connected, transmitting, self-mute and the rest
//	{"t":"tree","items":[...]}   channels and people, in Barnard's order
//	{"t":"menu","target":...,"items":[...]}   the actions menu
//	{"t":"prompt","label":...}   an action asks for text
//
// When the window closes its end, Barnard quits.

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

	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/uiterm"
)

const guiProtocolVersion = 1

type guiLink struct {
	file *os.File
	out  chan []byte

	// Only touched on the UI goroutine.
	lastState  string
	lastTree   string
	lastMenu   string
	menuOpen   bool
	menuTarget string
}

var guiWriteOnce sync.Once

// setupGUILink opens the control link and returns the commands read from it.
// The channel closes when the window closes its end.
func setupGUILink(fd int) (*guiLink, chan string, error) {
	file := os.NewFile(uintptr(fd), "gui")
	if file == nil {
		return nil, nil, fmt.Errorf("--gui-fd %d is not an open file", fd)
	}
	if _, err := file.Stat(); err != nil {
		return nil, nil, fmt.Errorf("--gui-fd %d is not an open file: %v", fd, err)
	}
	link := &guiLink{file: file, out: make(chan []byte, 4096)}
	commands := make(chan string)
	go func() {
		defer close(commands)
		reader := bufio.NewReader(file)
		for {
			line, err := reader.ReadString('\n')
			if line = strings.TrimRight(line, "\r\n"); line != "" {
				commands <- line
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		for data := range link.out {
			if _, err := file.Write(data); err != nil {
				// The window is gone; the reader sees that too and Barnard quits.
				for range link.out {
				}
				return
			}
		}
	}()
	return link, commands, nil
}

// mergeCommands forwards the FIFO's and the control link's commands into one
// channel. When the control link closes, "exit" is sent: Barnard must not go
// on talking in a channel nobody can see.
func mergeCommands(fifo chan string, gui chan string) chan string {
	if gui == nil {
		return fifo
	}
	merged := make(chan string)
	go func() {
		for fifo != nil || gui != nil {
			select {
			case cmd, ok := <-fifo:
				if !ok {
					fifo = nil
					continue
				}
				merged <- cmd
			case cmd, ok := <-gui:
				if !ok {
					gui = nil
					merged <- "exit"
					continue
				}
				merged <- cmd
			}
		}
	}()
	return merged
}

// guiSend may be called from any goroutine. It never blocks: if the window
// stops reading for thousands of lines, the newest are dropped.
func (b *Barnard) guiSend(message map[string]any) {
	if b.gui == nil {
		return
	}
	data, err := json.Marshal(message)
	if err != nil {
		return
	}
	select {
	case b.gui.out <- append(data, '\n'):
	default:
	}
}

// guiInit runs at the end of OnUiInitialize, on the UI goroutine.
func (b *Barnard) guiInit(ui *uiterm.Ui) {
	if b.gui == nil {
		return
	}
	ui.AddCommandListener(b.guiCommandSay, "say")
	ui.AddCommandListener(b.guiCommandPM, "pm")
	ui.AddCommandListener(b.guiCommandSlash, "slash")
	ui.AddCommandListener(b.guiCommandJoin, "join")
	ui.AddCommandListener(b.guiCommandSelect, "select")
	ui.AddCommandListener(b.guiCommandUser, "user")
	ui.AddCommandListener(b.guiCommandChannel, "channel")
	ui.AddCommandListener(b.guiCommandMicVolume, "micvolume")
	ui.AddCommandListener(b.guiCommandRemember, "remember")
	ui.AddCommandListener(b.guiCommandMenu, "menu")
	ui.AddCommandListener(b.guiCommandMenuAct, "menuact")
	ui.AddCommandListener(b.guiCommandMenuClose, "menuclose")
	ui.AddCommandListener(b.guiCommandPrompt, "prompt")
	ui.AddCommandListener(b.guiCommandPromptCancel, "promptcancel")
	ui.AddCommandListener(b.guiCommandRefresh, "refresh")
	b.guiSend(map[string]any{"t": "hello", "version": guiProtocolVersion})
	guiWriteOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(200 * time.Millisecond)
			defer ticker.Stop()
			for range ticker.C {
				b.Ui.Post(b.guiPublish)
			}
		}()
	})
}

// guiPublish sends the state, the list and an open menu when they changed.
// It runs on the UI goroutine.
func (b *Barnard) guiPublish() {
	if b.gui == nil {
		return
	}
	if data, err := json.Marshal(b.guiState()); err == nil && string(data) != b.gui.lastState {
		b.gui.lastState = string(data)
		b.guiSendRaw(data)
	}
	if data, err := json.Marshal(map[string]any{"t": "tree", "items": b.guiTree()}); err == nil && string(data) != b.gui.lastTree {
		b.gui.lastTree = string(data)
		b.guiSendRaw(data)
	}
	if b.gui.menuOpen {
		b.guiPublishMenu(false)
	}
}

func (b *Barnard) guiSendRaw(data []byte) {
	select {
	case b.gui.out <- append(append([]byte(nil), data...), '\n'):
	default:
	}
}

func (b *Barnard) guiState() map[string]any {
	state := map[string]any{
		"t":           "state",
		"server":      b.Address,
		"connected":   b.isConnected(),
		"tx":          b.isTransmitting(),
		"noise":       b.UserConfig.GetNoiseSuppressionEnabled(),
		"agc":         b.UserConfig.GetAGCEnabled(),
		"remember_tx": b.UserConfig.GetRememberTransmissionState(),
		"mic_volume":  int(math.Round(float64(b.UserConfig.GetMicVolume()) * 100)),
		"recording":   b.isRecordingActive(),
		"status":      strings.TrimSpace(b.statusText),
	}
	if b.Client != nil && b.isConnected() {
		b.Client.Do(func() {
			self := b.Client.Self
			if self == nil {
				return
			}
			state["name"] = self.Name
			state["session"] = self.Session
			state["self_muted"] = self.SelfMuted
			state["self_deafened"] = self.SelfDeafened
			if self.Channel != nil {
				state["channel"] = self.Channel.Name
				state["channel_id"] = self.Channel.ID
			}
		})
	}
	if u := b.selectedUserValue(); u != nil {
		state["pm_session"] = u.Session
		state["pm_name"] = u.Name
	}
	if p := b.pendingAdminPrompt; p != nil {
		state["prompt"] = p.label
	}
	return state
}

// guiTree lists the channels and the people in them in the order of
// Barnard's own list: in each channel its people by name, then its
// channels by name.
func (b *Barnard) guiTree() []map[string]any {
	items := []map[string]any{}
	if b.Client == nil || !b.isConnected() {
		return items
	}
	b.Client.Do(func() {
		root := b.Client.Channels[0]
		if root == nil {
			return
		}
		var selfSession uint32
		haveSelf := b.Client.Self != nil
		if haveSelf {
			selfSession = b.Client.Self.Session
		}
		var walk func(channel *gumble.Channel, depth int)
		walk = func(channel *gumble.Channel, depth int) {
			items = append(items, map[string]any{
				"kind":  "channel",
				"id":    channel.ID,
				"name":  channel.Name,
				"depth": depth,
				"muted": b.isChannelMuted(channel.ID),
				"users": len(channel.Users),
			})
			users := makeUsersArray(channel.Users)
			sort.Slice(users, func(i, j int) bool { return users[i].Name < users[j].Name })
			for _, user := range users {
				volume := user.Volume()*100 + float32(user.Boost()-1)*10
				items = append(items, map[string]any{
					"kind":          "user",
					"session":       user.Session,
					"name":          user.Name,
					"depth":         depth + 1,
					"channel_id":    channel.ID,
					"self":          haveSelf && user.Session == selfSession,
					"volume":        int(math.Round(float64(volume))),
					"local_muted":   user.LocallyMuted(),
					"muted":         user.Muted,
					"deafened":      user.Deafened,
					"self_muted":    user.SelfMuted,
					"self_deafened": user.SelfDeafened,
					"suppressed":    user.Suppressed,
					"priority":      user.PrioritySpeaker,
					"recording":     user.Recording,
					"registered":    user.IsRegistered(),
				})
			}
			children := make([]*gumble.Channel, 0, len(channel.Children))
			for _, child := range channel.Children {
				children = append(children, child)
			}
			sort.Slice(children, func(i, j int) bool { return children[i].Name < children[j].Name })
			for _, child := range children {
				walk(child, depth+1)
			}
		}
		walk(root, 0)
	})
	return items
}

func (b *Barnard) guiSelf() *gumble.User {
	if b.Client == nil || !b.isConnected() {
		return nil
	}
	var self *gumble.User
	b.Client.Do(func() { self = b.Client.Self })
	return self
}

func (b *Barnard) guiUser(token string) *gumble.User {
	session, err := strconv.ParseUint(strings.TrimSpace(token), 10, 32)
	if err != nil || b.Client == nil {
		return nil
	}
	var user *gumble.User
	b.Client.Do(func() { user = b.Client.Users[uint32(session)] })
	return user
}

func (b *Barnard) guiChannel(token string) *gumble.Channel {
	id, err := strconv.ParseUint(strings.TrimSpace(token), 10, 32)
	if err != nil || b.Client == nil {
		return nil
	}
	var channel *gumble.Channel
	b.Client.Do(func() { channel = b.Client.Channels[uint32(id)] })
	return channel
}

func (b *Barnard) guiCommandSay(ui *uiterm.Ui, text string) {
	self := b.guiSelf()
	if self == nil || self.Channel == nil {
		b.AddOutputLine("Not connected; the message was not sent")
		return
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	self.Channel.Send(text, false)
	b.AddOutputMessage(self, text)
}

func (b *Barnard) guiCommandPM(ui *uiterm.Ui, args string) {
	session, text, _ := strings.Cut(args, " ")
	self := b.guiSelf()
	if self == nil {
		b.AddOutputLine("Not connected; the message was not sent")
		return
	}
	user := b.guiUser(session)
	if user == nil {
		b.AddOutputLine("That person is no longer here; the message was not sent")
		return
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	user.Send(text)
	b.AddOutputPrivateMessage(self, user, text)
}

func (b *Barnard) guiCommandSlash(ui *uiterm.Ui, text string) {
	text = strings.TrimPrefix(strings.TrimSpace(text), "/")
	if text == "" {
		return
	}
	if !ui.DispatchCommand(text) {
		name, _, _ := strings.Cut(text, " ")
		b.AddOutputLine(fmt.Sprintf("Unknown command: /%s", name))
	}
}

func (b *Barnard) guiCommandJoin(ui *uiterm.Ui, args string) {
	self := b.guiSelf()
	if self == nil {
		b.AddOutputLine("Not connected")
		return
	}
	channel := b.guiChannel(args)
	if channel == nil && strings.TrimSpace(args) != "" {
		// Not a channel's number: a name or a path (join.go).
		channel = findChannel(b.Client, args)
	}
	if channel == nil {
		b.AddOutputLine("That channel is no longer there")
		return
	}
	self.Move(channel)
	b.SetSelectedUser(nil)
}

func (b *Barnard) guiCommandSelect(ui *uiterm.Ui, args string) {
	if b.guiSelf() == nil {
		return
	}
	if strings.TrimSpace(args) == "none" || strings.TrimSpace(args) == "" {
		b.SetSelectedUser(nil)
		return
	}
	user := b.guiUser(args)
	if user == nil {
		b.AddOutputLine("That person is no longer here")
		return
	}
	b.SetSelectedUser(user)
}

// guiTreeKey does what a key in Barnard's user and channel list does, with
// the keys set in ~/.barnard.toml.
func (b *Barnard) guiTreeKey(item TreeItem, name string) {
	var key *uiterm.Key
	switch name {
	case "mute":
		key = b.Hotkeys.MuteToggle
	case "up":
		key = b.Hotkeys.VolumeUp
	case "down":
		key = b.Hotkeys.VolumeDown
	case "reset":
		key = b.Hotkeys.VolumeReset
	default:
		b.AddOutputLine("Unknown list action: " + name)
		return
	}
	if key == nil || b.Hotkeys.MuteToggle == nil || b.Hotkeys.VolumeUp == nil || b.Hotkeys.VolumeDown == nil {
		b.AddOutputLine("This needs its key set in .barnard.toml (MuteToggle, VolumeUp, VolumeDown, VolumeReset)")
		return
	}
	b.TreeItemKeyPress(b.Ui, &b.UiTree, item, *key)
}

func (b *Barnard) guiCommandUser(ui *uiterm.Ui, args string) {
	session, action, _ := strings.Cut(strings.TrimSpace(args), " ")
	if b.guiSelf() == nil {
		b.AddOutputLine("Not connected")
		return
	}
	user := b.guiUser(session)
	if user == nil {
		b.AddOutputLine("That person is no longer here")
		return
	}
	b.guiTreeKey(TreeItem{User: user}, strings.TrimSpace(action))
}

func (b *Barnard) guiCommandChannel(ui *uiterm.Ui, args string) {
	id, action, _ := strings.Cut(strings.TrimSpace(args), " ")
	if b.guiSelf() == nil {
		b.AddOutputLine("Not connected")
		return
	}
	channel := b.guiChannel(id)
	if channel == nil {
		b.AddOutputLine("That channel is no longer there")
		return
	}
	b.guiTreeKey(TreeItem{Channel: channel}, strings.TrimSpace(action))
}

func (b *Barnard) guiCommandMicVolume(ui *uiterm.Ui, args string) {
	var volume float32
	switch strings.TrimSpace(args) {
	case "up":
		volume = b.adjustMicVolume(0.1)
	case "down":
		volume = b.adjustMicVolume(-0.1)
	case "reset":
		volume = b.setMicVolume(1)
	default:
		b.AddOutputLine("micvolume takes up, down or reset")
		return
	}
	b.AddOutputLine(fmt.Sprintf("Settings: microphone level %.0f percent", volume*100))
}

func (b *Barnard) guiCommandRemember(ui *uiterm.Ui, args string) {
	enabled := !b.UserConfig.GetRememberTransmissionState()
	if err := b.UserConfig.SetRememberTransmissionState(enabled, b.isTransmitting()); err != nil {
		b.AddOutputLine("Settings: could not save remember transmission state: " + err.Error())
		return
	}
	b.AddOutputLine("Settings: remember transmission state " + enabledLabel(enabled))
}

// guiCommandMenu opens the actions menu (F10) for a person, a channel,
// yourself or the server, as F10 on that line of Barnard's list does.
func (b *Barnard) guiCommandMenu(ui *uiterm.Ui, args string) {
	self := b.guiSelf()
	if self == nil {
		b.AddOutputLine("Admin: not connected")
		b.guiSend(map[string]any{"t": "menu", "open": false})
		return
	}
	kind, token, _ := strings.Cut(strings.TrimSpace(args), " ")
	b.keyboardHelpOpen = false
	b.adminTargetUser = nil
	b.adminTargetChan = self.Channel
	switch kind {
	case "user":
		user := b.guiUser(token)
		if user == nil {
			b.AddOutputLine("That person is no longer here")
			b.guiSend(map[string]any{"t": "menu", "open": false})
			return
		}
		b.adminTargetUser = user
		b.adminTargetChan = user.Channel
	case "self":
		b.adminTargetUser = self
		b.adminTargetChan = self.Channel
	case "channel":
		channel := b.guiChannel(token)
		if channel == nil {
			b.AddOutputLine("That channel is no longer there")
			b.guiSend(map[string]any{"t": "menu", "open": false})
			return
		}
		b.adminTargetChan = channel
	case "server":
		b.adminTargetChan = nil
	}
	// As OpenAdminMenu: ask what we may do, so the menu can hide the rest.
	if b.adminTargetChan != nil {
		b.adminTargetChan.RequestPermission()
	}
	var root *gumble.Channel
	b.Client.Do(func() { root = b.Client.Channels[0] })
	if root != nil && root != b.adminTargetChan {
		root.RequestPermission()
	}
	b.gui.menuOpen = true
	b.guiPublishMenu(true)
}

// guiMenuItems turns Barnard's actions menu into JSON. Each item has an id
// (its place: "3.1"); items that do something have "action":true. The
// keyboard help and "Close actions menu" items are left out: they are about
// the terminal screen, and the window has its own.
func (b *Barnard) guiMenuItems() ([]map[string]any, map[string]adminItem) {
	actions := map[string]adminItem{}
	var convert func(list []uiterm.TreeItem, prefix string) []map[string]any
	convert = func(list []uiterm.TreeItem, prefix string) []map[string]any {
		out := []map[string]any{}
		for index, entry := range list {
			item, ok := entry.(adminItem)
			if !ok {
				continue
			}
			if item.applicationAction && (item.label == "Open keyboard help" || item.label == "Close actions menu") {
				continue
			}
			id := prefix + strconv.Itoa(index)
			node := map[string]any{"id": id, "label": item.label}
			if item.action != nil {
				node["action"] = true
				actions[id] = item
			}
			if len(item.children) > 0 {
				node["children"] = convert(item.children, id+".")
			}
			out = append(out, node)
		}
		return out
	}
	return convert(b.AdminItemBuild(nil), ""), actions
}

func (b *Barnard) guiMenuTarget() string {
	if b.adminTargetUser != nil {
		return "user " + b.adminTargetUser.Name
	}
	if b.adminTargetChan != nil {
		return "channel " + b.adminTargetChan.Name
	}
	return "server"
}

func (b *Barnard) guiPublishMenu(force bool) {
	if b.Client == nil || b.Client.Self == nil {
		return
	}
	items, _ := b.guiMenuItems()
	data, err := json.Marshal(map[string]any{"t": "menu", "open": true, "target": b.guiMenuTarget(), "items": items})
	if err != nil {
		return
	}
	if force || string(data) != b.gui.lastMenu {
		b.gui.lastMenu = string(data)
		b.guiSendRaw(data)
	}
}

func (b *Barnard) guiCommandMenuAct(ui *uiterm.Ui, args string) {
	id, label, _ := strings.Cut(strings.TrimSpace(args), " ")
	if !b.gui.menuOpen || b.guiSelf() == nil {
		b.AddOutputLine("Admin: the actions menu is not open")
		return
	}
	_, actions := b.guiMenuItems()
	item, ok := actions[id]
	if !ok || (label != "" && item.label != label) {
		b.AddOutputLine("Admin: the menu changed; choose again")
		b.guiPublishMenu(true)
		return
	}
	if item.applicationAction {
		item.action()
	} else if !b.withValidAdminTargets(item.action) {
		b.AddOutputLine("Admin: action target is no longer available")
	}
	b.guiPublishMenu(true)
}

func (b *Barnard) guiCommandMenuClose(ui *uiterm.Ui, args string) {
	b.gui.menuOpen = false
	b.gui.lastMenu = ""
}

func (b *Barnard) guiCommandPrompt(ui *uiterm.Ui, text string) {
	if b.pendingAdminPrompt == nil {
		b.AddOutputLine("Admin: no question is waiting for an answer")
		return
	}
	b.handleAdminPrompt(text)
	if b.gui.menuOpen {
		b.guiPublishMenu(true)
	}
}

func (b *Barnard) guiCommandPromptCancel(ui *uiterm.Ui, args string) {
	if b.pendingAdminPrompt == nil {
		return
	}
	b.pendingAdminPrompt = nil
	b.AddOutputLine("Admin: prompt canceled")
	if self := b.guiSelf(); self != nil && self.Channel != nil {
		b.UpdateInputStatus(fmt.Sprintf("[%s]", self.Channel.Name))
	}
}

func (b *Barnard) guiCommandRefresh(ui *uiterm.Ui, args string) {
	b.gui.lastState = ""
	b.gui.lastTree = ""
	b.gui.lastMenu = ""
	b.guiPublish()
}
