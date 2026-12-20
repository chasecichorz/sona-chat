package main

// channels.go: Sona Chat's channel passwords, channel information, and
// channel order and links.
//
// Mumble has no password field on a channel. A password channel is two
// rules in the channel's access list, the ones Mumble's own "Password" box
// writes: everyone ("all") may not enter, and whoever gave the password
// ("#" and the password: an access token) may. Someone without the
// password is refused, and is then asked for it here. The password is
// kept per server in the settings file and sent at every connection, as
// Mumble keeps its access tokens, so the channel stays open to them.
// Administrators of a channel (Write permission) and the server's
// SuperUser always get in.

import (
	"fmt"
	"strconv"
	"strings"

	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/uiterm"
)

// pendingACLChange is a change to make to one channel's access list once
// the server has sent it.
type pendingACLChange struct {
	channelID uint32
	// apply changes the list; it returns false to send nothing back.
	apply func(acl *gumble.ACL) bool
}

// changeACL asks the server for a channel's access list and runs apply on
// it when it arrives (runPendingACL), then sends it back.
func (b *Barnard) changeACL(ch *gumble.Channel, apply func(acl *gumble.ACL)) {
	b.pendingACL = &pendingACLChange{channelID: ch.ID, apply: func(acl *gumble.ACL) bool {
		apply(acl)
		return true
	}}
	ch.RequestACL()
}

// withACL is changeACL for a change that may find nothing to do: apply
// returns whether to send the list back.
func (b *Barnard) withACL(ch *gumble.Channel, apply func(acl *gumble.ACL) bool) {
	b.pendingACL = &pendingACLChange{channelID: ch.ID, apply: apply}
	ch.RequestACL()
}

// runPendingACL runs the waiting change when its channel's list arrives.
// It says whether the list was for that change.
func (b *Barnard) runPendingACL(acl *gumble.ACL) bool {
	pending := b.pendingACL
	if pending == nil || acl == nil || acl.Channel == nil || acl.Channel.ID != pending.channelID {
		return false
	}
	b.pendingACL = nil
	if pending.apply(acl) {
		b.Client.Send(acl)
	}
	b.postUI(func() { b.adminACL = acl; b.UiAdmin.Rebuild(); b.Ui.Refresh() })
	return true
}

// isPasswordRule says whether a rule is one of the two a channel password
// is made of (see the top of this file).
func isPasswordRule(rule *gumble.ACLRule) bool {
	if rule == nil || rule.Inherited || rule.User != nil || rule.Group == nil {
		return false
	}
	name := rule.Group.Name
	if name == gumble.ACLGroupEveryone {
		return rule.Denied == gumble.PermissionEnter && rule.Granted == 0
	}
	return strings.HasPrefix(name, "#") && rule.Granted == gumble.PermissionEnter && rule.Denied == 0
}

// hasPassword says whether a channel's own access list has a password.
func hasPassword(acl *gumble.ACL) bool {
	for _, rule := range acl.Rules {
		if isPasswordRule(rule) && strings.HasPrefix(rule.Group.Name, "#") {
			return true
		}
	}
	return false
}

// setPassword replaces the channel's password, or takes it away when
// password is "". Every other rule stays as it was.
func setPassword(acl *gumble.ACL, password string) {
	kept := make([]*gumble.ACLRule, 0, len(acl.Rules)+2)
	for _, rule := range acl.Rules {
		if !isPasswordRule(rule) {
			kept = append(kept, rule)
		}
	}
	if password != "" {
		kept = append(kept,
			&gumble.ACLRule{AppliesCurrent: true, Group: &gumble.ACLGroup{Name: gumble.ACLGroupEveryone},
				Denied: gumble.PermissionEnter},
			&gumble.ACLRule{AppliesCurrent: true, Group: &gumble.ACLGroup{Name: "#" + password},
				Granted: gumble.PermissionEnter})
	}
	acl.Rules = kept
}

// validPassword says what is wrong with a password, or "" when it is fine.
// A space would split it in Mumble's group name.
func validPassword(password string) string {
	if password == "" {
		return "the password can't be empty"
	}
	if strings.ContainsAny(password, " \t\r\n") {
		return "the password can't have spaces in it"
	}
	return ""
}

func (b *Barnard) channelPasswordItems(ch *gumble.Channel) []uiterm.TreeItem {
	return []uiterm.TreeItem{
		adminItem{label: "Set channel password", action: func() {
			b.promptSecret("New password for "+ch.Name, func(password string) {
				if problem := validPassword(password); problem != "" {
					b.AddOutputLine("Channel password not set: " + problem)
					return
				}
				name := ch.Name
				b.changeACL(ch, func(acl *gumble.ACL) {
					setPassword(acl, password)
					b.AddOutputLine(fmt.Sprintf("Channel password set for %s. Only people who give it can come in.", name))
				})
				// You know it, so you can always come back in.
				b.rememberToken(password)
			})
		}},
		adminItem{label: "Remove channel password", action: func() {
			name := ch.Name
			b.withACL(ch, func(acl *gumble.ACL) bool {
				if !hasPassword(acl) {
					b.AddOutputLine(name + " has no password.")
					return false
				}
				setPassword(acl, "")
				b.AddOutputLine(fmt.Sprintf("Channel password removed for %s. Everyone can come in.", name))
				return true
			})
		}},
	}
}

// rememberToken saves a channel password for this server and sends the
// server every saved one, as Mumble does.
func (b *Barnard) rememberToken(password string) {
	tokens, err := b.UserConfig.AddToken(b.Address, password)
	if err != nil {
		b.AddOutputLine("The password works for now, but could not be saved: " + err.Error())
	}
	b.sendTokens(tokens)
}

func (b *Barnard) sendTokens(tokens []string) {
	b.Config.Tokens = gumble.AccessTokens(tokens)
	b.Client.Send(gumble.AccessTokens(tokens))
}

// pendingToken is a password someone typed at a channel's door. It is
// saved only once it lets them in, so a mistyped one is not kept.
type pendingToken struct {
	channelID uint32
	token     string
}

// withoutToken returns tokens without one of them.
func withoutToken(tokens []string, token string) []string {
	out := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if t != token {
			out = append(out, t)
		}
	}
	return out
}

// passwordWorked saves the password just tried once it got us into its
// channel.
func (b *Barnard) passwordWorked(e *gumble.UserChangeEvent) {
	pending := b.pendingToken
	if pending == nil || b.Client == nil || e.User != b.Client.Self || e.User.Channel == nil ||
		e.User.Channel.ID != pending.channelID {
		return
	}
	b.pendingToken = nil
	if _, err := b.UserConfig.AddToken(b.Address, pending.token); err != nil {
		b.AddOutputLine("You are in, but the password could not be saved: " + err.Error())
		return
	}
	b.AddOutputLine("The password is saved: next time " + e.User.Channel.Name + " lets you straight in.")
}

// offerChannelPassword: refused at a channel's door, ask for its password,
// then try again.
func (b *Barnard) offerChannelPassword(e *gumble.PermissionDeniedEvent) {
	if e.Type != gumble.PermissionDeniedPermission || e.Channel == nil ||
		e.Permission&gumble.PermissionEnter == 0 {
		return
	}
	if e.User != nil && b.Client != nil && e.User != b.Client.Self {
		return // someone else was refused (moving another person)
	}
	ch := e.Channel
	label := ch.Name + " has a password. Password"
	if pending := b.pendingToken; pending != nil && pending.channelID == ch.ID {
		// The one just tried was wrong: forget it.
		b.pendingToken = nil
		b.sendTokens(withoutToken([]string(b.Config.Tokens), pending.token))
		label = "That password was wrong. Password for " + ch.Name
	}
	b.postUI(func() {
		if b.pendingAdminPrompt != nil {
			return // another question is open: don't take it away
		}
		b.adminTargetUser = nil
		b.adminTargetChan = ch
		b.promptSecret(label, func(password string) {
			if password == "" {
				b.AddOutputLine("Not entered: no password given")
				return
			}
			b.pendingToken = &pendingToken{channelID: ch.ID, token: password}
			b.sendTokens(append(withoutToken([]string(b.Config.Tokens), password), password))
			b.Client.Self.Move(ch)
			b.AddOutputLine(fmt.Sprintf("Trying %s with the password", ch.Name))
		})
	})
}

func (b *Barnard) channelOrderItems(ch *gumble.Channel) []uiterm.TreeItem {
	items := []uiterm.TreeItem{
		adminItem{label: "Set channel position", action: func() {
			b.promptAdmin(fmt.Sprintf("Position for %s, now %d (lower numbers come first)", ch.Name, ch.Position),
				func(text string) {
					position, err := strconv.ParseInt(strings.TrimSpace(text), 10, 32)
					if err != nil {
						b.AddOutputLine("Channel position must be a whole number")
						return
					}
					ch.SetPosition(int32(position))
					b.AddOutputLine(fmt.Sprintf("Channel position %d sent for %s", position, ch.Name))
				})
		}},
	}
	self := b.Client.Self
	if self == nil || self.Channel == nil || self.Channel == ch {
		return items
	}
	mine := self.Channel
	linked := false
	for _, l := range ch.Links {
		if l == mine {
			linked = true
		}
	}
	if linked {
		items = append(items, adminItem{label: "Unlink " + ch.Name + " from " + mine.Name, action: func() {
			mine.Unlink(ch)
			b.AddOutputLine(fmt.Sprintf("Unlink sent: %s and %s", mine.Name, ch.Name))
		}})
	} else if b.adminCanChannel(mine, gumble.PermissionLinkChannel) {
		items = append(items, adminItem{label: "Link " + ch.Name + " with " + mine.Name, action: func() {
			mine.Link(ch)
			b.AddOutputLine(fmt.Sprintf("Link sent: %s and %s hear each other", mine.Name, ch.Name))
		}})
	}
	return items
}

// sayChannelInfo writes a channel's information in the output.
func (b *Barnard) sayChannelInfo(ch *gumble.Channel) {
	parts := []string{"Channel " + ch.Name}
	people := len(ch.Users)
	if ch.MaxUsers > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d people", people, ch.MaxUsers))
	} else {
		parts = append(parts, fmt.Sprintf("%d %s", people, plural(people, "person", "people")))
	}
	if ch.Temporary {
		parts = append(parts, "temporary")
	}
	if ch.Parent != nil {
		parts = append(parts, "inside "+ch.Parent.Name)
	}
	parts = append(parts, fmt.Sprintf("position %d", ch.Position))
	if len(ch.Links) > 0 {
		names := make([]string, 0, len(ch.Links))
		for _, l := range ch.Links {
			names = append(names, l.Name)
		}
		parts = append(parts, "linked with "+strings.Join(names, ", "))
	}
	if p := ch.Permission(); p != nil {
		if p.Has(gumble.PermissionEnter) {
			parts = append(parts, "you may enter")
		} else {
			parts = append(parts, "you may not enter, it may have a password")
		}
	}
	if d := strings.TrimSpace(ch.Description); d != "" {
		parts = append(parts, "description: "+d)
	} else if ch.DescriptionHash != nil {
		ch.RequestDescription()
		parts = append(parts, "description requested")
	}
	b.AddOutputLine(strings.Join(parts, "; "))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
