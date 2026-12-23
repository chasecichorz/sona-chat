package core

// menu.go: Barnard's actions menu (its F10), from Barnard's own admin.go,
// for any window: the Linux window shows it through Sona Chat's engine
// (cmd/sona-chat-engine), and the Windows window can show the same items.
// What it offers depends on what the server lets this person do; the
// server decides in the end and says so when something isn't allowed.
//
// Items that need words from the person (a reason, a new name) ask for them
// through the window (Asker). Without one they say they can't.

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/settings"
)

// MenuItem is one line of the actions menu. Action is nil for a line that
// only says something, or that holds Children.
type MenuItem struct {
	Label    string
	Children []MenuItem
	Action   func()
}

// MenuTarget is what the menu is for: a person (with the channel they are
// in), a channel, or the server (neither).
type MenuTarget struct {
	User       uint32
	HasUser    bool
	Channel    uint32
	HasChannel bool
}

// Asker is a window that can ask for a line of text. answer gets ok false
// when the person cancels. secret: a password, typed hidden.
type Asker interface {
	Ask(label string, secret bool, answer func(text string, ok bool))
}

// ask asks the window for text and runs then with the answer.
func (c *Core) ask(label string, secret bool, then func(string)) {
	asker, ok := c.ui.(Asker)
	if !ok {
		c.say("This needs an answer, which this window cannot ask for: " + label)
		return
	}
	asker.Ask(label, secret, func(text string, ok bool) {
		if !ok {
			c.line("Canceled: "+label, false)
			return
		}
		then(strings.TrimSpace(text))
	})
}

func (c *Core) gotBanList(list gumble.BanList) {
	c.menuMu.Lock()
	c.banList = list
	c.menuMu.Unlock()
	c.line(fmt.Sprintf("Admin: received %d bans", len(list)), true)
	c.changed()
}

func (c *Core) gotUserList(list gumble.RegisteredUsers) {
	c.menuMu.Lock()
	c.userList = list
	c.menuMu.Unlock()
	c.line(fmt.Sprintf("Admin: received %d registered users", len(list)), true)
	c.changed()
}

func (c *Core) gotACL(acl *gumble.ACL) {
	c.menuMu.Lock()
	c.lastACL = acl
	c.menuMu.Unlock()
	c.line("Admin: received ACLs for "+acl.Channel.Name, true)
	c.changed()
}

// menuTargets turns a target into the person and channel it means, or ok
// false when they are gone.
func (c *Core) menuTargets(t MenuTarget) (u *gumble.User, ch *gumble.Channel, self *gumble.User, ok bool) {
	client := c.Client()
	if client == nil || !c.Connected() {
		return nil, nil, nil, false
	}
	ok = true
	client.Do(func() {
		self = client.Self
		if t.HasUser {
			u = client.Users[t.User]
			if u == nil {
				ok = false
				return
			}
			ch = u.Channel
		}
		if t.HasChannel {
			ch = client.Channels[t.Channel]
			if ch == nil {
				ok = false
			}
		}
	})
	if self == nil {
		ok = false
	}
	return
}

// RequestMenuPermissions asks the server what this person may do where the
// menu is about, so the next ActionMenu shows the right items.
func (c *Core) RequestMenuPermissions(t MenuTarget) {
	_, ch, _, ok := c.menuTargets(t)
	if !ok {
		return
	}
	if ch != nil {
		ch.RequestPermission()
	}
	if r := c.root(); r != nil && r != ch {
		r.RequestPermission()
	}
}

func canChannel(ch *gumble.Channel, p gumble.Permission) bool {
	if ch == nil {
		return true
	}
	cur := ch.Permission()
	return cur == nil || cur.Has(p)
}

func (c *Core) canRoot(p gumble.Permission) bool { return canChannel(c.root(), p) }

func onOff(v bool) string {
	if v {
		return "on"
	}
	return "off"
}

// MenuTargetName is how the menu names its target: "user Ann",
// "channel Games" or "server".
func (c *Core) MenuTargetName(t MenuTarget) string {
	u, ch, _, ok := c.menuTargets(t)
	switch {
	case !ok:
		return "server"
	case u != nil:
		return "user " + u.Name
	case ch != nil:
		return "channel " + ch.Name
	}
	return "server"
}

// ActionMenu is Barnard's actions menu for a person, a channel or the
// server. It is nil when not connected or the target is gone.
func (c *Core) ActionMenu(t MenuTarget) []MenuItem {
	u, ch, self, ok := c.menuTargets(t)
	if !ok {
		return nil
	}
	target := c.MenuTargetName(t)
	items := []MenuItem{
		{Label: "Action target: " + target},
		{Label: "Audio settings", Children: c.audioSettingsItems()},
		{Label: "Information actions", Children: c.informationItems(u, ch, self)},
	}
	add := func(label string, children []MenuItem) {
		if len(children) > 0 {
			items = append(items, MenuItem{Label: label, Children: children})
		}
	}
	add("Selected user admin actions", c.userAdminItems(u, self))
	add("Roles and permissions", c.personItems(u))
	add("Channel admin actions", c.channelAdminItems(ch, self))
	if u == nil {
		add("Server administrators", c.serverAdminItems())
	}
	add("Ban list admin actions", c.banItems())
	add("Registered user admin actions", c.registeredUserItems())
	add("ACL admin actions", c.aclItems(u, ch))
	add("Context actions", c.contextActionItems(u, ch))
	return items
}

func (c *Core) audioSettingsItems() []MenuItem {
	snap := c.S.Snapshot()
	return []MenuItem{
		{Label: "Automatic gain control: " + onOff(snap.AGCEnabled) + "; Enter toggles", Action: func() { c.ToggleAGC() }},
		{Label: "Noise suppression: " + onOff(c.noise.IsEnabled()) + "; Enter toggles", Action: func() { c.ToggleNoiseSuppression() }},
		{Label: "Remember transmission state: " + onOff(snap.RememberTransmissionState) + "; Enter toggles", Action: func() { c.ToggleRememberTransmission() }},
		{Label: fmt.Sprintf("Microphone level: %.0f percent", snap.MicVolume*100)},
		{Label: "Increase microphone level by 10 percent", Action: func() { c.sayMicLevel(c.SetMicVolume(c.S.Snapshot().MicVolume + 0.1)) }},
		{Label: "Decrease microphone level by 10 percent", Action: func() { c.sayMicLevel(c.SetMicVolume(c.S.Snapshot().MicVolume - 0.1)) }},
		{Label: "Reset microphone level to 100 percent", Action: func() { c.sayMicLevel(c.SetMicVolume(1)) }},
	}
}

func (c *Core) sayMicLevel(v float32) {
	c.say(fmt.Sprintf("Microphone level %.0f percent", v*100))
}

// ToggleRememberTransmission turns "remember transmission state" on or off:
// with it on, the next connection starts talking (or not) as you left it.
func (c *Core) ToggleRememberTransmission() bool {
	on := !c.S.Snapshot().RememberTransmissionState
	tx := c.Transmitting()
	_ = c.S.Update(func(s *settings.Settings) {
		s.RememberTransmissionState = on
		s.TransmissionActive = on && tx
	})
	c.say("Remember transmission state " + onOff(on))
	c.changed()
	return on
}

func (c *Core) informationItems(u *gumble.User, ch *gumble.Channel, self *gumble.User) []MenuItem {
	items := []MenuItem{}
	if u != nil {
		items = append(items,
			MenuItem{Label: "Request user stats for " + u.Name, Action: func() {
				u.RequestStats()
				c.line("Actions: requested stats for "+u.Name, false)
			}},
			MenuItem{Label: "Request user comment for " + u.Name, Action: func() {
				u.RequestComment()
				c.line("Actions: requested comment for "+u.Name, false)
			}})
	}
	if ch != nil {
		id := ch.ID
		items = append(items,
			MenuItem{Label: "Move self to " + ch.Name, Action: func() {
				self.Move(ch)
				c.line("Actions: moving to "+ch.Name, false)
			}},
			MenuItem{Label: "Channel information for " + ch.Name, Action: func() { c.ChannelInfo(id) }},
			MenuItem{Label: "Request channel description for " + ch.Name, Action: func() {
				ch.RequestDescription()
				c.line("Actions: requested description for "+ch.Name, false)
			}},
			MenuItem{Label: "Request channel permissions for " + ch.Name, Action: func() {
				ch.RequestPermission()
				c.line("Actions: requested permissions for "+ch.Name, false)
				time.AfterFunc(time.Second, func() { c.sayPermissions(ch) })
			}})
	}
	if len(items) == 0 {
		return []MenuItem{{Label: "No information actions available"}}
	}
	return items
}

func (c *Core) sayPermissions(ch *gumble.Channel) {
	p := ch.Permission()
	if p == nil {
		c.say("The server has not said yet what you may do in " + ch.Name)
		return
	}
	c.say(fmt.Sprintf("Channel permissions for %s: %s", ch.Name, PermissionList(*p)))
}

func (c *Core) userAdminItems(u *gumble.User, self *gumble.User) []MenuItem {
	if u == nil {
		return nil
	}
	items := []MenuItem{}
	if c.canRoot(gumble.PermissionKick) {
		items = append(items, MenuItem{Label: "Kick " + u.Name, Action: func() {
			c.ask("Kick reason for "+u.Name, false, func(reason string) {
				u.Kick(reason)
				c.say("Admin: kick sent for " + u.Name)
			})
		}})
	}
	if c.canRoot(gumble.PermissionBan) {
		items = append(items, MenuItem{Label: "Ban " + u.Name, Action: func() {
			c.ask("Ban reason for "+u.Name, false, func(reason string) {
				u.Ban(reason)
				c.say("Admin: ban sent for " + u.Name)
			})
		}})
	}
	if canChannel(u.Channel, gumble.PermissionMuteDeafen) {
		items = append(items,
			MenuItem{Label: "Server mute: " + onOff(u.Muted), Action: func() {
				u.SetMuted(!u.Muted)
				c.say("Admin: server mute toggled for " + u.Name)
			}},
			MenuItem{Label: "Server deafen: " + onOff(u.Deafened), Action: func() {
				u.SetDeafened(!u.Deafened)
				c.say("Admin: server deafen toggled for " + u.Name)
			}},
			MenuItem{Label: "Suppress in channel: " + onOff(u.Suppressed), Action: func() {
				u.SetSuppressed(!u.Suppressed)
				c.say("Admin: suppress toggled for " + u.Name)
			}},
			MenuItem{Label: "Priority speaker: " + onOff(u.PrioritySpeaker), Action: func() {
				u.SetPrioritySpeaker(!u.PrioritySpeaker)
				c.say("Admin: priority speaker toggled for " + u.Name)
			}})
	}
	if self.Channel != nil && canChannel(self.Channel, gumble.PermissionMove) && u != self {
		mine := self.Channel
		items = append(items, MenuItem{Label: "Move user to current channel", Action: func() {
			u.Move(mine)
			c.say(fmt.Sprintf("Admin: move sent for %s to %s", u.Name, mine.Name))
		}})
	}
	if c.canRoot(gumble.PermissionRegister) && !u.IsRegistered() {
		items = append(items, MenuItem{Label: "Register user", Action: func() { c.Register(u.Session) }})
	}
	return items
}

// personItems: "Roles and permissions" on a person (core/admin.go).
func (c *Core) personItems(u *gumble.User) []MenuItem {
	if u == nil || u.Channel == nil {
		return nil
	}
	session, chID, chName := u.Session, u.Channel.ID, u.Channel.Name
	canRoot, canHere := c.CanChange(0), c.CanChange(chID)
	if !canRoot && !canHere {
		return nil
	}
	name := u.Name
	if !c.Registered(session) {
		items := []MenuItem{{Label: name + " is not registered. Roles and permissions need registration"}}
		if c.canRoot(gumble.PermissionRegister) {
			items = append(items, MenuItem{Label: "Register " + name, Action: func() { c.Register(session) }})
		}
		return items
	}
	items := []MenuItem{}
	if canRoot {
		items = append(items,
			MenuItem{Label: "Make " + name + " a server administrator", Action: func() { c.SetServerAdmin(session, true) }},
			MenuItem{Label: "Remove " + name + " as server administrator", Action: func() { c.SetServerAdmin(session, false) }})
	}
	if canHere && chID != 0 {
		items = append(items,
			MenuItem{Label: "Make " + name + " administrator of " + chName, Action: func() { c.SetChannelAdmin(session, true) }},
			MenuItem{Label: "Remove " + name + " as administrator of " + chName, Action: func() { c.SetChannelAdmin(session, false) }})
	}
	if canHere {
		items = append(items, MenuItem{Label: "Say " + name + "'s roles and permissions in " + chName, Action: func() { c.SayPerson(session) }})
		perms := []MenuItem{}
		for i, words := range Permissions() {
			i, words := i, words
			perms = append(perms, MenuItem{Label: strings.ToUpper(words[:1]) + words[1:], Children: []MenuItem{
				{Label: "Allow " + name + " to " + words, Action: func() { c.SetPermission(session, i, "allow") }},
				{Label: "Deny " + name + " to " + words, Action: func() { c.SetPermission(session, i, "deny") }},
				{Label: "Let the channel's usual rules decide whether " + name + " may " + words, Action: func() { c.SetPermission(session, i, "default") }},
			}})
		}
		items = append(items, MenuItem{Label: "Permissions for " + name + " in " + chName, Children: perms})
	}
	return items
}

func (c *Core) serverAdminItems() []MenuItem {
	if !c.CanChange(0) {
		return nil
	}
	return []MenuItem{{Label: "List server administrators", Action: func() { c.ListServerAdmins() }}}
}

func (c *Core) channelAdminItems(ch *gumble.Channel, self *gumble.User) []MenuItem {
	if ch == nil {
		return nil
	}
	id := ch.ID
	items := []MenuItem{}
	addChannel := func(temporary bool) func() {
		what := "New channel name under "
		if temporary {
			what = "Temporary channel name under "
		}
		return func() {
			c.ask(what+ch.Name, false, func(name string) {
				if name == "" {
					c.say("Admin: channel name required")
					return
				}
				ch.Add(name, temporary)
				c.say("Admin: create channel sent for " + name)
			})
		}
	}
	if canChannel(ch, gumble.PermissionMakeChannel) {
		items = append(items, MenuItem{Label: "Create child channel", Action: addChannel(false)})
	}
	if canChannel(ch, gumble.PermissionMakeTemporaryChannel) {
		items = append(items, MenuItem{Label: "Create temporary child channel", Action: addChannel(true)})
	}
	if canChannel(ch, gumble.PermissionWrite) {
		items = append(items,
			MenuItem{Label: "Rename channel", Action: func() {
				c.ask("New name for "+ch.Name, false, func(name string) {
					if name == "" {
						c.say("Admin: channel name required")
						return
					}
					ch.SetName(name)
					c.say("Admin: rename channel sent for " + ch.Name)
				})
			}},
			MenuItem{Label: "Set channel description", Action: func() {
				c.ask("Description for "+ch.Name, false, func(text string) {
					ch.SetDescription(text)
					c.say("Admin: channel description sent for " + ch.Name)
				})
			}},
			MenuItem{Label: "Set max users", Action: func() {
				c.ask("Max users for "+ch.Name+" (0 for server default)", false, func(text string) {
					n, err := strconv.ParseUint(text, 10, 32)
					if err != nil {
						c.say("Admin: max users must be a number")
						return
					}
					ch.SetMaxUsers(uint32(n))
					c.say("Admin: max users sent for " + ch.Name)
				})
			}},
			MenuItem{Label: "Set channel password", Action: func() {
				c.ask("New password for "+ch.Name, true, func(pw string) {
					if pw == "" {
						c.say("Channel password not set: no password given")
						return
					}
					c.SetChannelPassword(id, pw)
				})
			}},
			MenuItem{Label: "Remove channel password", Action: func() { c.SetChannelPassword(id, "") }},
			MenuItem{Label: "Set channel position", Action: func() {
				c.ask(fmt.Sprintf("Position for %s, now %d (lower numbers come first)", ch.Name, ch.Position), false, func(text string) {
					pos, err := strconv.ParseInt(text, 10, 32)
					if err != nil {
						c.say("Channel position must be a whole number")
						return
					}
					c.SetChannelPosition(id, int32(pos))
				})
			}})
	}
	if linked, other := c.LinkedWithMine(id); other && self.Channel != nil {
		mine := self.Channel.Name
		if linked {
			items = append(items, MenuItem{Label: "Unlink " + ch.Name + " from " + mine, Action: func() { c.SetLinked(id, false) }})
		} else if canChannel(self.Channel, gumble.PermissionLinkChannel) {
			items = append(items, MenuItem{Label: "Link " + ch.Name + " with " + mine, Action: func() { c.SetLinked(id, true) }})
		}
	}
	if canChannel(ch, gumble.PermissionWrite) && !ch.IsRoot() {
		items = append(items, MenuItem{Label: "Delete channel", Action: func() {
			c.ask("Type delete to remove channel "+ch.Name, false, func(text string) {
				if strings.ToLower(text) != "delete" {
					c.say("Admin: delete channel canceled")
					return
				}
				ch.Remove()
				c.say("Admin: delete channel sent for " + ch.Name)
			})
		}})
	}
	if len(ch.Links) > 0 && canChannel(ch, gumble.PermissionLinkChannel) {
		items = append(items, MenuItem{Label: "Unlink all channels", Action: func() {
			ch.Unlink()
			c.say("Admin: unlink all sent for " + ch.Name)
		}})
	}
	return items
}

func (c *Core) banItems() []MenuItem {
	if !c.canRoot(gumble.PermissionBan) {
		return nil
	}
	items := []MenuItem{
		{Label: "Request ban list", Action: func() {
			if client := c.Client(); client != nil {
				client.RequestBanList()
				c.line("Admin: requested ban list", false)
			}
		}},
		{Label: "Add manual ban", Action: func() { c.ask("Ban as ip/mask minutes reason", false, c.addManualBan) }},
	}
	c.menuMu.Lock()
	bans := append(gumble.BanList(nil), c.banList...)
	c.menuMu.Unlock()
	for i, ban := range bans {
		i := i
		items = append(items, MenuItem{Label: fmt.Sprintf("Ban %d: %s %s", i+1, ban.Address.String(), ban.Reason),
			Children: []MenuItem{{Label: "Unban this entry", Action: func() { c.unban(i) }}}})
	}
	return items
}

func (c *Core) addManualBan(text string) {
	parts := strings.Fields(text)
	if len(parts) < 3 {
		c.say("Admin: write ip/mask minutes reason")
		return
	}
	ip, network, err := net.ParseCIDR(parts[0])
	if err != nil {
		c.say("Admin: ban address must be CIDR, for example 192.0.2.1/32")
		return
	}
	minutes, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || minutes < 0 || minutes > int64((1<<63-1)/time.Minute) {
		c.say("Admin: ban minutes must be a number of minutes")
		return
	}
	client := c.Client()
	if client == nil {
		return
	}
	c.menuMu.Lock()
	c.banList.Add(ip, network.Mask, strings.Join(parts[2:], " "), time.Duration(minutes)*time.Minute)
	list := c.banList
	c.menuMu.Unlock()
	client.Send(list)
	c.say("Admin: manual ban sent")
}

func (c *Core) unban(i int) {
	client := c.Client()
	c.menuMu.Lock()
	if i < 0 || i >= len(c.banList) || client == nil {
		c.menuMu.Unlock()
		c.say("Admin: that ban is no longer in the list")
		return
	}
	c.banList[i].Unban()
	list := c.banList
	c.menuMu.Unlock()
	client.Send(list)
	c.say(fmt.Sprintf("Admin: unban sent for entry %d", i+1))
}

func (c *Core) registeredUserItems() []MenuItem {
	if !c.canRoot(gumble.PermissionRegister) {
		return nil
	}
	items := []MenuItem{{Label: "Request registered user list", Action: func() {
		if client := c.Client(); client != nil {
			client.RequestUserList()
			c.line("Admin: requested registered user list", false)
		}
	}}}
	c.menuMu.Lock()
	users := append(gumble.RegisteredUsers(nil), c.userList...)
	c.menuMu.Unlock()
	for _, ru := range users {
		ru := ru
		items = append(items, MenuItem{Label: fmt.Sprintf("Registered user %d: %s", ru.UserID, ru.Name), Children: []MenuItem{
			{Label: "Rename " + ru.Name, Action: func() {
				c.ask("New name for "+ru.Name, false, func(name string) {
					if name == "" {
						c.say("Admin: registered user name required")
						return
					}
					ru.SetName(name)
					c.sendUserList()
					c.say(fmt.Sprintf("Admin: rename registered user sent for %d", ru.UserID))
				})
			}},
			{Label: "Deregister " + ru.Name, Action: func() {
				c.ask("Type deregister to remove "+ru.Name, false, func(text string) {
					if strings.ToLower(text) != "deregister" {
						c.say("Admin: deregister canceled")
						return
					}
					ru.Deregister()
					c.sendUserList()
					c.say("Admin: deregister sent for " + ru.Name)
				})
			}},
		}})
	}
	return items
}

func (c *Core) sendUserList() {
	client := c.Client()
	if client == nil {
		return
	}
	c.menuMu.Lock()
	list := c.userList
	c.menuMu.Unlock()
	client.Send(list)
}

func (c *Core) aclItems(u *gumble.User, ch *gumble.Channel) []MenuItem {
	if ch == nil || !canChannel(ch, gumble.PermissionWrite) {
		return nil
	}
	items := []MenuItem{{Label: "Request ACLs for " + ch.Name, Action: func() {
		ch.RequestACL()
		c.line("Admin: requested ACLs for "+ch.Name, false)
	}}}
	c.menuMu.Lock()
	acl := c.lastACL
	c.menuMu.Unlock()
	if acl == nil || acl.Channel != ch {
		return append(items, MenuItem{Label: "No ACL loaded for this channel"})
	}
	if u != nil && u.IsRegistered() {
		for _, p := range commonPermissions {
			p := p
			items = append(items, MenuItem{Label: "Toggle user grant " + p.name, Action: func() {
				c.editACL(acl, func() bool {
					rule := aclRule(acl, "user", strconv.FormatUint(uint64(u.UserID), 10))
					if rule == nil {
						return false
					}
					rule.Granted ^= p.permission
					rule.Denied &^= p.permission
					return true
				}, "Admin: ACL grant toggled for "+u.Name)
			}})
		}
	} else if u != nil {
		items = append(items, MenuItem{Label: "Selected user is not registered; user ACL toggles unavailable"})
	}
	items = append(items, MenuItem{Label: "Inherit ACLs: " + onOff(acl.Inherits), Action: func() {
		c.editACL(acl, func() bool { acl.Inherits = !acl.Inherits; return true },
			"Admin: ACL inheritance toggled for "+acl.Channel.Name)
	}})
	for i, rule := range acl.Rules {
		items = append(items, MenuItem{Label: fmt.Sprintf("Rule %d: %s grant=%s deny=%s", i+1, aclSubject(rule),
			PermissionList(rule.Granted), PermissionList(rule.Denied))})
	}
	items = append(items, MenuItem{Label: "Advanced raw ACL command", Action: func() {
		c.ask("acl grant|deny permission user ID or group NAME", false, func(text string) {
			c.AdminCommand("acl " + text)
		})
	}})
	return items
}

func (c *Core) editACL(acl *gumble.ACL, change func() bool, done string) {
	client := c.Client()
	if client == nil {
		return
	}
	c.menuMu.Lock()
	ok := change()
	c.menuMu.Unlock()
	if ok {
		client.Send(acl)
		c.say(done)
	}
}

// aclRule finds or adds the rule for a user (by registration number) or a
// group. Call with menuMu held.
func aclRule(acl *gumble.ACL, kind, subject string) *gumble.ACLRule {
	switch kind {
	case "user":
		id64, err := strconv.ParseUint(subject, 10, 32)
		if err != nil {
			return nil
		}
		id := uint32(id64)
		for _, r := range acl.Rules {
			if r.User != nil && r.User.UserID == id {
				return r
			}
		}
		r := &gumble.ACLRule{AppliesCurrent: true, User: &gumble.ACLUser{UserID: id}}
		acl.Rules = append(acl.Rules, r)
		return r
	case "group":
		for _, r := range acl.Rules {
			if r.Group != nil && r.Group.Name == subject {
				return r
			}
		}
		r := &gumble.ACLRule{AppliesCurrent: true, Group: &gumble.ACLGroup{Name: subject}}
		acl.Rules = append(acl.Rules, r)
		return r
	}
	return nil
}

func (c *Core) contextActionItems(u *gumble.User, ch *gumble.Channel) []MenuItem {
	client := c.Client()
	if client == nil {
		return nil
	}
	var actions []*gumble.ContextAction
	client.Do(func() {
		for _, a := range client.ContextActions {
			actions = append(actions, a)
		}
	})
	if len(actions) == 0 {
		return []MenuItem{{Label: "No context actions available"}}
	}
	items := []MenuItem{}
	for _, a := range actions {
		a := a
		label := a.Label
		if label == "" {
			label = a.Name
		}
		children := []MenuItem{}
		sent := func() { c.say("Admin: context action sent: " + a.Name) }
		if a.Type&gumble.ContextActionServer != 0 {
			children = append(children, MenuItem{Label: "Trigger on server", Action: func() { a.Trigger(); sent() }})
		}
		if a.Type&gumble.ContextActionUser != 0 && u != nil {
			children = append(children, MenuItem{Label: "Trigger on user " + u.Name, Action: func() { a.TriggerUser(u); sent() }})
		}
		if a.Type&gumble.ContextActionChannel != 0 && ch != nil {
			children = append(children, MenuItem{Label: "Trigger on channel " + ch.Name, Action: func() { a.TriggerChannel(ch); sent() }})
		}
		items = append(items, MenuItem{Label: label, Children: children})
	}
	return items
}

// ---- Barnard's /admin command ----

// AdminCommand runs Barnard's typed admin commands (/admin in its message
// box): kick, ban, mute, deafen, suppress, priority, move, channel,
// renameuser, deregister, acl, context.
func (c *Core) AdminCommand(text string) {
	f := strings.Fields(text)
	client := c.Client()
	if client == nil || client.Self == nil || !c.Connected() {
		c.say("Admin: not connected")
		return
	}
	if len(f) == 0 {
		c.say("Admin: kick, ban, mute, deafen, suppress, priority, move, channel, renameuser, deregister, acl or context")
		return
	}
	userAndReason := func() (*gumble.User, string) {
		if len(f) < 2 {
			c.say("Admin: user required")
			return nil, ""
		}
		u := c.findUser(f[1])
		if u == nil {
			c.say("Admin: user not found: " + f[1])
		}
		return u, strings.Join(f[2:], " ")
	}
	switch f[0] {
	case "kick":
		if u, reason := userAndReason(); u != nil {
			u.Kick(reason)
			c.say("Admin: kick sent for " + u.Name)
		}
	case "ban":
		if u, reason := userAndReason(); u != nil {
			u.Ban(reason)
			c.say("Admin: ban sent for " + u.Name)
		}
	case "mute", "deafen", "suppress", "priority":
		u, rest := userAndReason()
		if u == nil {
			return
		}
		var current bool
		var set func(bool)
		switch f[0] {
		case "mute":
			current, set = u.Muted, u.SetMuted
		case "deafen":
			current, set = u.Deafened, u.SetDeafened
		case "suppress":
			current, set = u.Suppressed, u.SetSuppressed
		case "priority":
			current, set = u.PrioritySpeaker, u.SetPrioritySpeaker
		}
		state, ok := toggleState(rest, current)
		if !ok {
			c.say("Admin: state must be on, off, or toggle")
			return
		}
		set(state)
		c.say(fmt.Sprintf("Admin: %s set to %s for %s", f[0], onOff(state), u.Name))
	case "move":
		if len(f) < 3 {
			c.say("Admin: write move, the person, and the channel")
			return
		}
		u, ch := c.findUser(f[1]), c.findChannel(strings.Join(f[2:], " "))
		if u == nil || ch == nil {
			c.say("Admin: person or channel not found")
			return
		}
		u.Move(ch)
		c.say(fmt.Sprintf("Admin: move sent for %s to %s", u.Name, ch.Name))
	case "channel":
		c.channelCommand(f)
	case "renameuser", "deregister":
		if len(f) < 2 {
			c.say("Admin: registered user required")
			return
		}
		ru := c.findRegisteredUser(f[1])
		if ru == nil {
			c.say("Admin: registered user not found; request the registered user list first")
			return
		}
		if f[0] == "renameuser" {
			if len(f) < 3 {
				c.say("Admin: new name required")
				return
			}
			ru.SetName(strings.Join(f[2:], " "))
			c.sendUserList()
			c.say(fmt.Sprintf("Admin: rename registered user sent for %d", ru.UserID))
		} else {
			ru.Deregister()
			c.sendUserList()
			c.say("Admin: deregister sent for " + ru.Name)
		}
	case "acl":
		c.aclCommand(f[1:])
	case "context":
		c.contextCommand(f)
	default:
		c.say("Admin: unknown command " + f[0])
	}
}

func toggleState(text string, current bool) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "", "toggle":
		return !current, true
	case "on", "true", "yes", "1":
		return true, true
	case "off", "false", "no", "0":
		return false, true
	}
	return false, false
}

func (c *Core) channelCommand(f []string) {
	if len(f) < 3 {
		c.say("Admin: write channel add, temp, rename, describe, delete or maxusers, then the channel")
		return
	}
	ch := c.findChannel(f[2])
	if ch == nil {
		c.say("Admin: channel not found")
		return
	}
	rest := strings.Join(f[3:], " ")
	switch f[1] {
	case "add", "temp":
		if rest == "" {
			c.say("Admin: child channel name required")
			return
		}
		ch.Add(rest, f[1] == "temp")
		c.say("Admin: create channel sent for " + rest)
	case "rename":
		if rest == "" {
			c.say("Admin: new channel name required")
			return
		}
		ch.SetName(rest)
		c.say("Admin: rename channel sent")
	case "describe":
		ch.SetDescription(rest)
		c.say("Admin: channel description sent")
	case "delete":
		if ch.IsRoot() {
			c.say("Admin: cannot delete the root channel")
			return
		}
		ch.Remove()
		c.say("Admin: delete channel sent")
	case "maxusers":
		n, err := strconv.ParseUint(strings.TrimSpace(rest), 10, 32)
		if err != nil {
			c.say("Admin: max users must be a number")
			return
		}
		ch.SetMaxUsers(uint32(n))
		c.say("Admin: max users sent")
	default:
		c.say("Admin: unknown channel command " + f[1])
	}
}

func (c *Core) aclCommand(f []string) {
	if len(f) == 0 || f[0] == "request" {
		client := c.Client()
		ch := (*gumble.Channel)(nil)
		if len(f) > 1 {
			ch = c.findChannel(strings.Join(f[1:], " "))
		} else if client != nil && client.Self != nil {
			ch = client.Self.Channel
		}
		if ch == nil {
			c.say("Admin: channel not found")
			return
		}
		ch.RequestACL()
		c.line("Admin: requested ACLs for "+ch.Name, false)
		return
	}
	c.menuMu.Lock()
	acl := c.lastACL
	c.menuMu.Unlock()
	if acl == nil {
		c.say("Admin: request ACLs before editing")
		return
	}
	if len(f) < 4 || (f[0] != "grant" && f[0] != "deny") {
		c.say("Admin: write acl grant or deny, a permission, then user and a number, or group and a name")
		return
	}
	perm, ok := parsePermission(f[1])
	if !ok {
		c.say("Admin: unknown permission " + f[1])
		return
	}
	c.editACL(acl, func() bool {
		rule := aclRule(acl, f[2], strings.Join(f[3:], " "))
		if rule == nil {
			return false
		}
		if f[0] == "grant" {
			rule.Granted ^= perm
			rule.Denied &^= perm
		} else {
			rule.Denied ^= perm
			rule.Granted &^= perm
		}
		return true
	}, "Admin: ACL update sent")
}

func (c *Core) contextCommand(f []string) {
	client := c.Client()
	if len(f) < 2 || client == nil {
		c.say("Admin: write context, the action, then server, user or channel and the target")
		return
	}
	var a *gumble.ContextAction
	client.Do(func() { a = client.ContextActions[f[1]] })
	if a == nil {
		c.say("Admin: context action not found")
		return
	}
	scope := "server"
	if len(f) > 2 {
		scope = f[2]
	}
	target := strings.Join(f[min(len(f), 3):], " ")
	switch scope {
	case "server":
		a.Trigger()
	case "user":
		u := c.findUser(target)
		if u == nil {
			c.say("Admin: user not found")
			return
		}
		a.TriggerUser(u)
	case "channel":
		ch := c.findChannel(target)
		if ch == nil {
			c.say("Admin: channel not found")
			return
		}
		a.TriggerChannel(ch)
	default:
		c.say("Admin: context scope must be server, user, or channel")
		return
	}
	c.say("Admin: context action sent: " + a.Name)
}

// findUser finds a person by session number or name.
func (c *Core) findUser(token string) (found *gumble.User) {
	client := c.Client()
	if client == nil {
		return nil
	}
	client.Do(func() {
		if s, err := strconv.ParseUint(token, 10, 32); err == nil {
			if found = client.Users[uint32(s)]; found != nil {
				return
			}
		}
		for _, u := range client.Users {
			if strings.EqualFold(u.Name, token) {
				found = u
				return
			}
		}
	})
	return found
}

// findChannel finds a channel by number or name.
func (c *Core) findChannel(token string) (found *gumble.Channel) {
	client := c.Client()
	if client == nil {
		return nil
	}
	token = strings.TrimSpace(token)
	client.Do(func() {
		if id, err := strconv.ParseUint(token, 10, 32); err == nil {
			if found = client.Channels[uint32(id)]; found != nil {
				return
			}
		}
		for _, ch := range client.Channels {
			if strings.EqualFold(ch.Name, token) {
				found = ch
				return
			}
		}
	})
	return found
}

func (c *Core) findRegisteredUser(token string) *gumble.RegisteredUser {
	c.menuMu.Lock()
	defer c.menuMu.Unlock()
	if id, err := strconv.ParseUint(token, 10, 32); err == nil {
		for _, u := range c.userList {
			if u.UserID == uint32(id) {
				return u
			}
		}
	}
	for _, u := range c.userList {
		if strings.EqualFold(u.Name, token) {
			return u
		}
	}
	return nil
}

type permissionOption struct {
	name       string
	permission gumble.Permission
}

var commonPermissions = []permissionOption{
	{"write", gumble.PermissionWrite},
	{"enter", gumble.PermissionEnter},
	{"speak", gumble.PermissionSpeak},
	{"mute_deafen", gumble.PermissionMuteDeafen},
	{"move", gumble.PermissionMove},
	{"kick", gumble.PermissionKick},
	{"ban", gumble.PermissionBan},
}

var otherPermissions = []permissionOption{
	{"traverse", gumble.PermissionTraverse},
	{"make_channel", gumble.PermissionMakeChannel},
	{"link_channel", gumble.PermissionLinkChannel},
	{"whisper", gumble.PermissionWhisper},
	{"text_message", gumble.PermissionTextMessage},
	{"make_temp_channel", gumble.PermissionMakeTemporaryChannel},
	{"register", gumble.PermissionRegister},
	{"register_self", gumble.PermissionRegisterSelf},
}

func parsePermission(text string) (gumble.Permission, bool) {
	for _, o := range append(append([]permissionOption(nil), commonPermissions...), otherPermissions...) {
		if o.name == text {
			return o.permission, true
		}
	}
	return 0, false
}

// PermissionList names the permissions in p, as Barnard writes them.
func PermissionList(p gumble.Permission) string {
	if p == 0 {
		return "none"
	}
	names := []string{}
	for _, o := range append(append([]permissionOption(nil), commonPermissions...), otherPermissions...) {
		if p.Has(o.permission) {
			names = append(names, o.name)
		}
	}
	return strings.Join(names, ",")
}

func aclSubject(rule *gumble.ACLRule) string {
	if rule.User != nil {
		if rule.User.Name != "" {
			return "user " + rule.User.Name
		}
		return fmt.Sprintf("user %d", rule.User.UserID)
	}
	if rule.Group != nil {
		return "group " + rule.Group.Name
	}
	return "all"
}

// FormatUserStats is Barnard's line for a person's connection statistics.
func FormatUserStats(u *gumble.User) string {
	st := u.Stats
	connected := "unknown"
	if !st.Connected.IsZero() {
		connected = time.Since(st.Connected).Round(time.Second).String()
	}
	ip := "unknown"
	if st.IP != nil {
		ip = st.IP.String()
	}
	v := st.Version
	major, minor, patch := (&v).SemanticVersion()
	version := fmt.Sprintf("%d.%d.%d", major, minor, patch)
	if extra := strings.TrimSpace(strings.Join([]string{v.Release, v.OS, v.OSVersion}, " ")); extra != "" {
		version += " " + extra
	}
	return fmt.Sprintf("User stats for %s: version %s, connected %s, idle %s, bandwidth %d, UDP ping %.1f ms, TCP ping %.1f ms, IP %s, Opus %s",
		u.Name, version, connected, st.Idle.Round(time.Second), st.Bandwidth, st.UDPPingAverage, st.TCPPingAverage, ip, onOff(st.Opus))
}
