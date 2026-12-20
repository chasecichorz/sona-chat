package gumble

import "testing"

func TestUDPFrameNumberPreservesProducerSequenceGaps(t *testing.T) {
	c := &Client{udpProtobuf: true}

	next := func(sequence int64, final bool) uint64 {
		c.udpMu.Lock()
		defer c.udpMu.Unlock()
		return c.nextUDPFrameNumberLocked(sequence, final)
	}

	for i, test := range []struct {
		sequence int64
		final    bool
		want     uint64
	}{
		{sequence: 0, want: 0},
		{sequence: 1, want: 1},
		{sequence: 3, want: 3}, // sequence 2 was discarded
		{sequence: 4, final: true, want: 4},
		{sequence: 0, want: 5}, // a new talk burst stays monotonic
	} {
		if got := next(test.sequence, test.final); got != test.want {
			t.Fatalf("case %d: frame number = %d, want %d", i, got, test.want)
		}
	}
}
