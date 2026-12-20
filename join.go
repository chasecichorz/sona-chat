package main

// join.go: -channel NAME, the channel Sona Chat goes into once it is
// connected. Sona Manager's "Talk to a Sona helper by voice" uses it to
// bring someone straight into the Support channel of Sona's server.
//
// NAME is a channel's name, or a path from the top such as "Games/Poker".
// SONA_CHAT_CHANNEL gives it too, for a window that starts Sona Chat.
// The control link's "join" (gui.go) takes such a name as well as a number.
// It is done once, at the first connection: whoever moves on afterwards
// is not brought back when the connection comes back.

import (
	"fmt"
	"strings"

	"git.stormux.org/storm/barnard/gumble/gumble"
)

// findChannel finds a channel by its path from the top, or else by its
// name anywhere on the server.
func findChannel(client *gumble.Client, name string) *gumble.Channel {
	var found *gumble.Channel
	client.Do(func() {
		root := client.Channels[0]
		if root == nil {
			return
		}
		parts := []string{}
		for _, p := range strings.Split(name, "/") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			return
		}
		if found = root.Find(parts...); found != nil || len(parts) > 1 {
			return
		}
		for _, ch := range client.Channels {
			if strings.EqualFold(ch.Name, parts[0]) {
				found = ch
				return
			}
		}
	})
	return found
}

// joinStartChannel goes into the -channel channel, once.
func (b *Barnard) joinStartChannel() {
	name := strings.TrimSpace(b.JoinChannel)
	b.JoinChannel = ""
	if name == "" || b.Client == nil || b.Client.Self == nil {
		return
	}
	ch := findChannel(b.Client, name)
	if ch == nil {
		b.AddOutputLine(fmt.Sprintf("There is no channel %s on this server.", name))
		return
	}
	if b.Client.Self.Channel == ch {
		return
	}
	// With a password, the server refuses and Sona Chat asks for it
	// (offerChannelPassword).
	b.Client.Self.Move(ch)
	b.AddOutputLine("Going into " + ch.Name)
}
