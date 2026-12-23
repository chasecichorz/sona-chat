package core

// admin.go: channel passwords, channel information, order and links, and
// roles and permissions for people, for the window (on Windows) as Barnard's
// actions menu has them on Linux. The access list changes themselves are in
// package aclutil, shared by both.
//
// Everything here answers with a spoken history line. A change fetches the
// channel's access list, changes one thing, and sends it back.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"git.stormux.org/storm/barnard/aclutil"
	"git.stormux.org/storm/barnard/gumble/gumble"
)

// PasswordAsker is a window that can ask for a channel's password, typed
// hidden. answer gets "" when the person cancels. Without it, a password
// channel only says it refused.
type PasswordAsker interface {
	AskChannelPassword(channel string, wrong bool, answer func(password string))
}

type pendingACL struct {
	channelID uint32
	apply     func(acl *gumble.ACL) bool
}

type pendingToken struct {
	channelID uint32
	token     string
}

// Permissions are the ones offered per person, in plain words, in order.
func Permissions() []string {
	out := make([]string, 0, len(aclutil.PersonPermissions))
	for _, p := range aclutil.PersonPermissions {
		out = append(out, p.Words)
	}
	return out
}

func (c *Core) say(text string) { c.line(text, true) }

// withACL fetches a channel's access list and runs apply on it; apply says
// whether to send it back.
//
// Mumble servers take only a few messages in quick succession and drop the
// rest without a word (messageburst and messagelimit in their settings).
// When the list doesn't come, that is said, so nobody waits for nothing.
func (c *Core) withACL(ch *gumble.Channel, apply func(acl *gumble.ACL) bool) {
	p := &pendingACL{channelID: ch.ID, apply: apply}
	c.adminMu.Lock()
	c.pendingACL = p
	c.adminMu.Unlock()
	ch.RequestACL()
	time.AfterFunc(aclAnswerTime, func() {
		c.adminMu.Lock()
		late := c.pendingACL == p
		if late {
			c.pendingACL = nil
		}
		c.adminMu.Unlock()
		if late {
			c.say("The server didn't answer. Wait a moment and try again.")
		}
	})
}

// aclAnswerTime is how long the server's access list may take.
const aclAnswerTime = 6 * time.Second

func (c *Core) runPendingACL(acl *gumble.ACL) {
	if acl == nil || acl.Channel == nil {
		return
	}
	c.adminMu.Lock()
	pending := c.pendingACL
	if pending == nil || pending.channelID != acl.Channel.ID {
		c.adminMu.Unlock()
		c.gotACL(acl)
		return
	}
	c.pendingACL = nil
	c.adminMu.Unlock()
	if pending.apply(acl) {
		client := c.Client()
		if client != nil {
			client.Send(acl)
		}
	}
}

func (c *Core) root() *gumble.Channel { return c.channelByID(0) }

// CanChange says whether this person may change a channel (Write): true
// also while the server hasn't said yet. The server decides in the end.
func (c *Core) CanChange(id uint32) bool {
	ch := c.channelByID(id)
	if ch == nil {
		return false
	}
	p := ch.Permission()
	return p == nil || p.Has(gumble.PermissionWrite)
}

// AskPermissions asks the server what this person may do in a channel and
// in Root, so the next menu is right.
func (c *Core) AskPermissions(id uint32) {
	if ch := c.channelByID(id); ch != nil {
		ch.RequestPermission()
	}
	if r := c.root(); r != nil {
		r.RequestPermission()
	}
}

// ----- channels -----

// ChannelInfo says a channel's people, limit, place, links, whether you may
// enter, and its description.
func (c *Core) ChannelInfo(id uint32) {
	ch := c.channelByID(id)
	if ch == nil {
		return
	}
	people := len(c.usersIn(ch))
	parts := []string{"Channel " + ch.Name}
	if ch.MaxUsers > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d people", people, ch.MaxUsers))
	} else if people == 1 {
		parts = append(parts, "1 person")
	} else {
		parts = append(parts, fmt.Sprintf("%d people", people))
	}
	if ch.Temporary {
		parts = append(parts, "temporary")
	}
	if ch.Parent != nil {
		parts = append(parts, "inside "+ch.Parent.Name)
	}
	parts = append(parts, fmt.Sprintf("position %d", ch.Position))
	if len(ch.Links) > 0 {
		names := []string{}
		for _, l := range ch.Links {
			names = append(names, l.Name)
		}
		sort.Strings(names)
		parts = append(parts, "linked with "+strings.Join(names, ", "))
	}
	if p := ch.Permission(); p != nil {
		if p.Has(gumble.PermissionEnter) {
			parts = append(parts, "you may enter")
		} else {
			parts = append(parts, "you may not enter, it may have a password")
		}
	}
	if d := strings.TrimSpace(Esc(ch.Description)); d != "" {
		parts = append(parts, "description: "+d)
	} else if ch.DescriptionHash != nil {
		ch.RequestDescription()
	}
	c.say(strings.Join(parts, "; "))
}

// SetChannelPassword puts a password on a channel ("" takes it away).
func (c *Core) SetChannelPassword(id uint32, password string) {
	ch := c.channelByID(id)
	if ch == nil {
		return
	}
	if password != "" {
		if problem := aclutil.ValidPassword(password); problem != "" {
			c.say("Channel password not set: " + problem + ".")
			return
		}
	}
	name := ch.Name
	c.withACL(ch, func(acl *gumble.ACL) bool {
		if password == "" && !aclutil.HasPassword(acl) {
			c.say(name + " has no password.")
			return false
		}
		aclutil.SetPassword(acl, password)
		if password == "" {
			c.say("Channel password removed for " + name + ". Everyone can come in.")
		} else {
			c.say("Channel password set for " + name + ". Only people who give it can come in.")
		}
		return true
	})
	if password != "" {
		// You know it, so you can always come back in.
		c.rememberToken(password)
	}
}

func (c *Core) serverAddress() string {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	return c.server.Address()
}

func (c *Core) sendTokens(tokens []string) {
	client := c.Client()
	if client == nil {
		return
	}
	client.Config.Tokens = gumble.AccessTokens(tokens)
	client.Send(gumble.AccessTokens(tokens))
}

func (c *Core) rememberToken(password string) {
	address := c.serverAddress()
	if err := c.S.AddToken(address, password); err != nil {
		c.say("The password works for now, but could not be saved: " + err.Error())
	}
	c.sendTokens(c.S.GetTokens(address))
}

func withoutToken(tokens []string, token string) []string {
	out := []string{}
	for _, t := range tokens {
		if t != token {
			out = append(out, t)
		}
	}
	return out
}

// offerChannelPassword: refused at a channel's door, ask for its password.
func (c *Core) offerChannelPassword(e *gumble.PermissionDeniedEvent) {
	if e.Type != gumble.PermissionDeniedPermission || e.Channel == nil ||
		e.Permission&gumble.PermissionEnter == 0 {
		return
	}
	client := c.Client()
	if client == nil || (e.User != nil && e.User != client.Self) {
		return
	}
	asker, ok := c.ui.(PasswordAsker)
	if !ok {
		return
	}
	ch := e.Channel
	wrong := false
	c.adminMu.Lock()
	if p := c.pendingToken; p != nil && p.channelID == ch.ID {
		// The one just tried was wrong: forget it.
		c.pendingToken = nil
		wrong = true
		c.adminMu.Unlock()
		c.sendTokens(withoutToken([]string(client.Config.Tokens), p.token))
	} else {
		c.adminMu.Unlock()
	}
	asker.AskChannelPassword(ch.Name, wrong, func(password string) {
		if password == "" {
			c.say("Not entered: no password given.")
			return
		}
		c.adminMu.Lock()
		c.pendingToken = &pendingToken{channelID: ch.ID, token: password}
		c.adminMu.Unlock()
		tokens := append(withoutToken([]string(client.Config.Tokens), password), password)
		c.sendTokens(tokens)
		c.Join(ch.ID)
	})
}

// passwordWorked saves the password just tried once it got us in.
func (c *Core) passwordWorked(e *gumble.UserChangeEvent) {
	c.adminMu.Lock()
	p := c.pendingToken
	client := e.Client
	if p == nil || client == nil || e.User != client.Self || e.User.Channel == nil ||
		e.User.Channel.ID != p.channelID {
		c.adminMu.Unlock()
		return
	}
	c.pendingToken = nil
	c.adminMu.Unlock()
	if err := c.S.AddToken(c.serverAddress(), p.token); err != nil {
		c.say("You are in, but the password could not be saved: " + err.Error())
		return
	}
	c.say("The password is saved: next time " + e.User.Channel.Name + " lets you straight in.")
}

// SetChannelPosition sets a channel's place in the order (lower first).
func (c *Core) SetChannelPosition(id uint32, position int32) {
	if ch := c.channelByID(id); ch != nil {
		ch.SetPosition(position)
		c.say(fmt.Sprintf("Channel position %d sent for %s.", position, ch.Name))
	}
}

// LinkedWithMine says whether a channel is linked with the one you are in,
// and whether it is another channel at all.
func (c *Core) LinkedWithMine(id uint32) (linked, other bool) {
	client := c.Client()
	ch := c.channelByID(id)
	if client == nil || ch == nil || client.Self == nil || client.Self.Channel == nil ||
		client.Self.Channel == ch {
		return false, false
	}
	for _, l := range ch.Links {
		if l == client.Self.Channel {
			return true, true
		}
	}
	return false, true
}

// SetLinked links a channel with yours, or unlinks it.
func (c *Core) SetLinked(id uint32, link bool) {
	client := c.Client()
	ch := c.channelByID(id)
	if client == nil || ch == nil || client.Self == nil || client.Self.Channel == nil {
		return
	}
	mine := client.Self.Channel
	if link {
		mine.Link(ch)
		c.say(fmt.Sprintf("Link sent: %s and %s hear each other.", mine.Name, ch.Name))
	} else {
		mine.Unlink(ch)
		c.say(fmt.Sprintf("Unlink sent: %s and %s.", mine.Name, ch.Name))
	}
}

// ----- people -----

// Registered says whether a person is registered (needed for roles).
func (c *Core) Registered(session uint32) bool {
	u := c.userBySession(session)
	return u != nil && u.IsRegistered()
}

// Register registers a person (they need a certificate; Sona Chat makes
// one for everyone on Windows).
func (c *Core) Register(session uint32) {
	if u := c.userBySession(session); u != nil {
		u.Register()
		c.say("Register sent for " + u.Name + ". Open the menu again to give them roles.")
	}
}

// SetServerAdmin makes a registered person a server administrator or not.
func (c *Core) SetServerAdmin(session uint32, on bool) {
	u, r := c.userBySession(session), c.root()
	if u == nil || r == nil || !u.IsRegistered() {
		return
	}
	name, id := u.Name, u.UserID
	c.withACL(r, func(acl *gumble.ACL) bool {
		if !aclutil.SetGroupMember(acl, aclutil.AdminGroup, id, on) {
			if on {
				c.say(name + " is already a server administrator.")
			} else {
				c.say(name + " is not a server administrator.")
			}
			return false
		}
		if on {
			c.say(name + " is now a server administrator: they can run every channel.")
		} else {
			c.say(name + " is no longer a server administrator.")
		}
		return true
	})
}

// SetChannelAdmin makes a registered person an administrator of the
// channel they are in, or not.
func (c *Core) SetChannelAdmin(session uint32, on bool) {
	u := c.userBySession(session)
	if u == nil || u.Channel == nil || !u.IsRegistered() {
		return
	}
	name, id, ch := u.Name, u.UserID, u.Channel
	c.withACL(ch, func(acl *gumble.ACL) bool {
		if !aclutil.SetGroupMember(acl, aclutil.AdminGroup, id, on) {
			if on {
				c.say(name + " is already an administrator of " + ch.Name + ".")
			} else {
				c.say(name + " is not an administrator of " + ch.Name + " itself.")
			}
			return false
		}
		if on {
			c.say(name + " is now an administrator of " + ch.Name + ".")
		} else {
			c.say(name + " is no longer an administrator of " + ch.Name + ".")
		}
		return true
	})
}

// SetPermission allows ("allow"), denies ("deny") or leaves to the
// channel ("default") one of Permissions() for a person in their channel.
func (c *Core) SetPermission(session uint32, which int, how string) {
	u := c.userBySession(session)
	if u == nil || u.Channel == nil || !u.IsRegistered() || which < 0 ||
		which >= len(aclutil.PersonPermissions) {
		return
	}
	p := aclutil.PersonPermissions[which]
	name, id, ch := u.Name, u.UserID, u.Channel
	c.withACL(ch, func(acl *gumble.ACL) bool {
		if !aclutil.SetPersonPermission(acl, id, p.Permission, how) {
			c.say("No change: that was already so for " + name + ".")
			return false
		}
		switch how {
		case "allow":
			c.say(fmt.Sprintf("%s may now %s in %s.", name, p.Words, ch.Name))
		case "deny":
			c.say(fmt.Sprintf("%s may no longer %s in %s.", name, p.Words, ch.Name))
		default:
			c.say(fmt.Sprintf("For %s, the channel's usual rules decide who may %s in %s.", name, p.Words, ch.Name))
		}
		return true
	})
}

// SayPerson says a person's roles and own rules in their channel.
func (c *Core) SayPerson(session uint32) {
	u := c.userBySession(session)
	if u == nil || u.Channel == nil || !u.IsRegistered() {
		return
	}
	name, id := u.Name, u.UserID
	c.withACL(u.Channel, func(acl *gumble.ACL) bool {
		c.say(aclutil.DescribePerson(acl, id, name))
		return false
	})
}

// ListServerAdmins says who is in Root's admin group.
func (c *Core) ListServerAdmins() {
	r := c.root()
	if r == nil {
		return
	}
	c.withACL(r, func(acl *gumble.ACL) bool {
		g := aclutil.GroupByName(acl, aclutil.AdminGroup)
		names := []string{}
		if g != nil {
			for id, user := range g.UsersAdd {
				if _, out := g.UsersRemove[id]; out {
					continue
				}
				if user.Name != "" {
					names = append(names, user.Name)
				} else {
					names = append(names, fmt.Sprintf("registered number %d", id))
				}
			}
		}
		sort.Strings(names)
		if len(names) == 0 {
			c.say("Server administrators: none besides SuperUser.")
		} else {
			c.say(fmt.Sprintf("Server administrators (%d): %s.", len(names), strings.Join(names, ", ")))
		}
		return false
	})
}

// PersonChannel is the channel a person is in: its ID and name.
func (c *Core) PersonChannel(session uint32) (uint32, string, bool) {
	u := c.userBySession(session)
	if u == nil || u.Channel == nil {
		return 0, "", false
	}
	return u.Channel.ID, u.Channel.Name, true
}

// ChannelByName finds a channel by name.
func (c *Core) ChannelByName(name string) (uint32, bool) {
	client := c.Client()
	if client == nil {
		return 0, false
	}
	var found uint32
	ok := false
	client.Do(func() {
		for id, ch := range client.Channels {
			if strings.EqualFold(ch.Name, name) {
				found, ok = id, true
				return
			}
		}
	})
	return found, ok
}
