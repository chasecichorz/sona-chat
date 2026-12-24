package gumble

import (
	"bytes"
	"io"
	"net"
	"testing"
)

// fixedEncoder encodes every buffer to the same bytes.
type fixedEncoder struct{ out []byte }

func (*fixedEncoder) ID() int { return 4 }
func (e *fixedEncoder) Encode([]int16, int, int) ([]byte, error) {
	return append([]byte(nil), e.out...), nil
}
func (*fixedEncoder) Reset() {}

// Monitor my audio: the listener is given each packet exactly as it is
// sent, and the last of a burst is marked.
func TestSentAudioListenerGetsThePacketsAsSent(t *testing.T) {
	local, remote := net.Pipe()
	defer local.Close()
	defer remote.Close()
	go func() { _, _ = io.Copy(io.Discard, remote) }()

	config := NewConfig()
	config.DisableUDP = true
	client := &Client{Config: config, Conn: NewConn(local), AudioEncoder: &fixedEncoder{out: []byte{1, 2, 3}}}

	type got struct {
		data  []byte
		final bool
	}
	var heard []got
	client.SetSentAudioListener(func(data []byte, final bool) {
		heard = append(heard, got{append([]byte(nil), data...), final})
	})
	frame := make(AudioBuffer, config.AudioFrameSize())
	if err := frame.writeAudio(client, 0, false); err != nil {
		t.Fatal(err)
	}
	if err := frame.writeAudio(client, 1, true); err != nil {
		t.Fatal(err)
	}
	if len(heard) != 2 || !bytes.Equal(heard[0].data, []byte{1, 2, 3}) || heard[0].final || !heard[1].final {
		t.Fatalf("the listener heard %+v, want the packet twice, the second one last", heard)
	}

	// Taken away: nothing more.
	client.SetSentAudioListener(nil)
	if err := frame.writeAudio(client, 2, false); err != nil {
		t.Fatal(err)
	}
	if len(heard) != 2 {
		t.Fatalf("after SetSentAudioListener(nil) the listener still heard a packet")
	}
}
