package core

import (
	"fmt"
	"sort"
	"strings"

	"git.stormux.org/storm/barnard/gumble/gumble"
)

// Node is a channel or a person in the tree the window shows.
type Node struct {
	IsUser   bool
	ID       uint32 // channel ID, or the person's session
	Name     string
	Text     string // what the screen reader reads
	Self     bool   // this person is you, or this is your channel
	Children []*Node
}

// Key tells channels and people apart.
func (n *Node) Key() string {
	if n.IsUser {
		return fmt.Sprintf("u%d", n.ID)
	}
	return fmt.Sprintf("c%d", n.ID)
}

func userText(u *gumble.User, self bool, recording bool) string {
	parts := []string{Esc(u.Name)}
	if self {
		parts[0] += " (you)"
	}
	switch {
	case u.LocallyMuted():
		parts = append(parts, "muted for you")
	case u.Deafened:
		parts = append(parts, "deafened by the server")
	case u.Muted:
		parts = append(parts, "muted by the server")
	case u.SelfDeafened:
		parts = append(parts, "deafened")
	case u.SelfMuted:
		parts = append(parts, "muted")
	case u.Suppressed:
		parts = append(parts, "suppressed")
	}
	if recording {
		parts = append(parts, "recording")
	}
	if !self {
		if v := VolumePercent(u); v != 100 {
			parts = append(parts, fmt.Sprintf("volume %d%%", v))
		}
	}
	return strings.Join(parts, ", ")
}

// Tree returns the server's channels and the people in them, or nil when
// not connected. Each channel lists its people first, then its channels,
// as Barnard does.
func (c *Core) Tree() *Node {
	client := c.Client()
	if client == nil || !c.Connected() {
		return nil
	}
	var root *Node
	client.Do(func() {
		var selfSession uint32
		var selfChannel uint32
		hasSelf := false
		if client.Self != nil {
			selfSession = client.Self.Session
			hasSelf = true
			if client.Self.Channel != nil {
				selfChannel = client.Self.Channel.ID
			}
		}
		var build func(ch *gumble.Channel) *Node
		build = func(ch *gumble.Channel) *Node {
			n := &Node{ID: ch.ID, Name: ch.Name, Self: hasSelf && ch.ID == selfChannel}
			users := make([]*gumble.User, 0, len(ch.Users))
			for _, u := range ch.Users {
				users = append(users, u)
			}
			sort.Slice(users, func(i, j int) bool {
				return strings.ToLower(users[i].Name) < strings.ToLower(users[j].Name)
			})
			for _, u := range users {
				self := hasSelf && u.Session == selfSession
				n.Children = append(n.Children, &Node{
					IsUser: true, ID: u.Session, Name: u.Name, Self: self,
					Text: userText(u, self, u.Recording),
				})
			}
			children := make([]*gumble.Channel, 0, len(ch.Children))
			for _, sub := range ch.Children {
				children = append(children, sub)
			}
			sort.Slice(children, func(i, j int) bool {
				if children[i].Position != children[j].Position {
					return children[i].Position < children[j].Position
				}
				return strings.ToLower(children[i].Name) < strings.ToLower(children[j].Name)
			})
			for _, sub := range children {
				n.Children = append(n.Children, build(sub))
			}
			text := Esc(ch.Name)
			if text == "" {
				text = "Root"
			}
			switch len(users) {
			case 0:
			case 1:
				text += ", 1 person"
			default:
				text += fmt.Sprintf(", %d people", len(users))
			}
			if c.mutedChannelsLocked(ch.ID) {
				text += ", muted for you"
			}
			n.Text = text
			return n
		}
		if ch, ok := client.Channels[0]; ok && ch != nil {
			root = build(ch)
		}
	})
	return root
}

func (c *Core) mutedChannelsLocked(id uint32) bool {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.mutedChannels[id]
}

// SelfChannel is the ID of your channel.
func (c *Core) SelfChannel() (uint32, bool) {
	client := c.Client()
	if client == nil || client.Self == nil {
		return 0, false
	}
	var id uint32
	ok := false
	client.Do(func() {
		if client.Self.Channel != nil {
			id, ok = client.Self.Channel.ID, true
		}
	})
	return id, ok
}

// UserName is the name of the person with that session.
func (c *Core) UserName(session uint32) string {
	if u := c.userBySession(session); u != nil {
		return u.Name
	}
	return ""
}

// UserBySessionName finds a person by name.
func (c *Core) UserByName(name string) (uint32, bool) {
	client := c.Client()
	if client == nil {
		return 0, false
	}
	var found uint32
	ok := false
	client.Do(func() {
		for s, u := range client.Users {
			if strings.EqualFold(u.Name, name) {
				found, ok = s, true
				return
			}
		}
	})
	return found, ok
}
