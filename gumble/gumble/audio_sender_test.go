package gumble

import (
	"sync"
	"testing"
)

func TestAudioSenderDropsOldestWithoutCompressingSequence(t *testing.T) {
	type writeCall struct {
		sequence int64
		final    bool
	}

	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	writes := make(chan writeCall, 4)
	sender := newAudioSender(1, 2, func(_ AudioBuffer, sequence int64, final bool) error {
		once.Do(func() {
			close(started)
			<-release
		})
		writes <- writeCall{sequence: sequence, final: final}
		return nil
	})

	sender.Send(AudioBuffer{0})
	sender.Send(AudioBuffer{1})
	<-started
	sender.Send(AudioBuffer{2})
	sender.Send(AudioBuffer{3})
	if sender.Send(AudioBuffer{4}) {
		t.Fatal("congested send did not report a dropped frame")
	}
	if got := sender.Dropped(); got != 1 {
		t.Fatalf("dropped frames = %d, want 1", got)
	}
	sender.Close()
	close(release)

	want := []writeCall{{sequence: 0}, {sequence: 1}, {sequence: 3}, {sequence: 4, final: true}}
	for i, expected := range want {
		got := <-writes
		if got != expected {
			t.Fatalf("write %d = %+v, want %+v", i, got, expected)
		}
	}
}

func TestAudioSenderCloseWithoutFrames(t *testing.T) {
	writes := make(chan struct{}, 1)
	sender := newAudioSender(1, 1, func(AudioBuffer, int64, bool) error {
		writes <- struct{}{}
		return nil
	})
	sender.Close()
	select {
	case <-writes:
		t.Fatal("empty stream wrote an audio packet")
	default:
	}
}
