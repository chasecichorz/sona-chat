package gumble

import (
	"testing"
	"time"

	"git.stormux.org/storm/barnard/gumble/gumble/MumbleProto"
	"google.golang.org/protobuf/proto"
)

// Regression: an out-of-order user move to an unknown channel used to lock
// volatile twice, permanently deadlocking subsequent protocol handling.
func TestUserStateUnknownChannelDoesNotDeadlock(t *testing.T) {
	c := &Client{Config: NewConfig(), Users: make(Users), Channels: make(Channels)}
	c.Users.create(1)
	id, channel := uint32(1), uint32(99)
	data, _ := proto.Marshal(&MumbleProto.UserState{Session: &id, ChannelId: &channel})
	if err := c.handleUserState(data); err != errInvalidProtobuf {
		t.Fatalf("got %v", err)
	}
	locked := make(chan struct{})
	go func() { c.volatile.Lock(); c.volatile.Unlock(); close(locked) }()
	select {
	case <-locked:
	case <-time.After(time.Second):
		t.Fatal("volatile lock was left locked")
	}
}

type userStateListener struct {
	EventListener
	event *UserChangeEvent
}

func (l *userStateListener) OnUserChange(event *UserChangeEvent) {
	l.event = event
}

func TestUserStateEventPreservesSelfMuteAndDeafFields(t *testing.T) {
	channel := &Channel{ID: 0, Users: make(Users)}
	c := &Client{
		Config:   NewConfig(),
		Users:    make(Users),
		Channels: Channels{0: channel},
		state:    uint32(StateSynced),
	}
	user := c.Users.create(1)
	user.Channel = channel
	channel.Users[user.Session] = user
	listener := &userStateListener{}
	c.Config.Attach(listener)

	session, selfMute, selfDeaf := uint32(1), true, false
	data, err := proto.Marshal(&MumbleProto.UserState{
		Session:  &session,
		SelfMute: &selfMute,
		SelfDeaf: &selfDeaf,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.handleUserState(data); err != nil {
		t.Fatal(err)
	}
	if listener.event == nil || listener.event.SelfMute == nil || listener.event.SelfDeaf == nil {
		t.Fatalf("self state fields were not preserved: %#v", listener.event)
	}
	if !*listener.event.SelfMute || *listener.event.SelfDeaf {
		t.Fatalf("unexpected self state values: mute=%t deaf=%t", *listener.event.SelfMute, *listener.event.SelfDeaf)
	}
}
