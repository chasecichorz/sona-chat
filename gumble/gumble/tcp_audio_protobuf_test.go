package gumble

import (
	"net"
	"testing"
	"time"
)

// Regression: Mumble 1.5 decodes UDPTunnel packets as native protobuf UDP
// envelopes. Sending the legacy tunnel envelope made a current server silently
// discard otherwise valid Opus audio when UDP was unavailable.
func TestWriteAudioUsesProtobufEnvelopeForTCPFallback(t *testing.T) {
	local, remote := net.Pipe()
	defer remote.Close()
	c := &Client{Config: NewConfig(), Conn: NewConn(local), udpProtobuf: true}
	c.Config.DisableUDP = true
	result := make(chan struct {
		typ  uint16
		data []byte
		err  error
	}, 1)
	go func() {
		typ, data, err := NewConn(remote).ReadPacket()
		result <- struct {
			typ  uint16
			data []byte
			err  error
		}{typ, data, err}
	}()
	if err := c.WriteAudio(4, 2, 300, true, []byte{0xaa, 0xbb}, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.err != nil || got.typ != 1 {
		t.Fatalf("packet: type=%d err=%v", got.typ, got.err)
	}
	want := mustDecodeHex("00080220ac022a02aabb800101")
	if string(got.data) != string(want) {
		t.Fatalf("payload=%x want=%x", got.data, want)
	}
}

// Regression: once an authenticated UDP response arrived, readRoutine used to
// discard every later TCP UDPTunnel packet. If the server moved voice back to
// TCP after the UDP return path failed, incoming audio stayed silent until the
// client restarted and cleared udpActive.
func TestReadRoutineAcceptsTCPAudioWhileUDPIsActive(t *testing.T) {
	local, remote := net.Pipe()
	config := NewConfig()
	listener := &terminatorListener{packets: make(chan *AudioPacket, 1)}
	config.AttachAudio(listener)
	user := &User{Session: 1, Name: "speaker", decoder: &terminatorDecoder{}}
	client := &Client{
		Config:      config,
		Conn:        NewConn(local),
		Users:       Users{user.Session: user},
		end:         make(chan struct{}),
		state:       uint32(StateSynced),
		udpActive:   true,
		udpProtobuf: true,
	}
	go client.readRoutine()

	// Native UDP type byte followed by MumbleUDP.Audio fields:
	// sender_session=1, frame_number=1, opus_data={0x01}.
	payload := mustDecodeHex("00180120012a0101")
	if err := NewConn(remote).WritePacket(1, payload); err != nil {
		t.Fatal(err)
	}

	select {
	case packet := <-listener.packets:
		if packet.Sender != user {
			t.Fatalf("TCP-tunneled audio sender = %v; want %v", packet.Sender, user)
		}
	case <-time.After(time.Second):
		t.Fatal("TCP-tunneled audio was discarded while UDP was active")
	}

	if err := remote.Close(); err != nil {
		t.Fatal(err)
	}
	<-client.end
}
