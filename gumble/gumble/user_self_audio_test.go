package gumble

import (
	"net"
	"testing"

	"git.stormux.org/storm/barnard/gumble/gumble/MumbleProto"
	"google.golang.org/protobuf/proto"
)

func TestSetSelfMutedAndDeafenedWritesOneCombinedState(t *testing.T) {
	tests := []struct {
		name     string
		muted    bool
		deafened bool
	}{
		{name: "deafen", muted: true, deafened: true},
		{name: "undeafen and remain muted", muted: true},
		{name: "undeafen and unmute"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			local, remote := net.Pipe()
			defer local.Close()
			defer remote.Close()

			client := &Client{Conn: NewConn(local)}
			user := &User{Session: 7, client: client}
			written := make(chan struct{})
			go func() {
				user.SetSelfMutedAndDeafened(test.muted, test.deafened)
				close(written)
			}()

			packetType, data, err := NewConn(remote).ReadPacket()
			if err != nil {
				t.Fatal(err)
			}
			if packetType != 9 {
				t.Fatalf("packet type = %d, want UserState (9)", packetType)
			}
			var state MumbleProto.UserState
			if err := proto.Unmarshal(data, &state); err != nil {
				t.Fatal(err)
			}
			if state.SelfMute == nil || *state.SelfMute != test.muted {
				t.Fatalf("self mute = %v, want %v", state.SelfMute, test.muted)
			}
			if state.SelfDeaf == nil || *state.SelfDeaf != test.deafened {
				t.Fatalf("self deafen = %v, want %v", state.SelfDeaf, test.deafened)
			}
			<-written
		})
	}
}
