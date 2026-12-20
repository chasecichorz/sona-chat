package gumble

import (
	"math"
	"sync/atomic"

	"git.stormux.org/storm/barnard/log"
)

type outgoingAudioFrame struct {
	buffer   AudioBuffer
	sequence int64
}

type audioFrameWriter func(AudioBuffer, int64, bool) error

// AudioSender decouples real-time audio production from encoding and network
// writes while keeping no more than a small, fixed amount of stale audio.
// AudioSender has one producer and must not be used after Close.
type AudioSender struct {
	frames    chan outgoingAudioFrame
	frameStep int64
	next      int64
	dropped   atomic.Uint64
	write     audioFrameWriter
}

func newAudioSender(frameStep int64, queueFrames int, write audioFrameWriter) *AudioSender {
	s := &AudioSender{
		frames:    make(chan outgoingAudioFrame, queueFrames),
		frameStep: frameStep,
		write:     write,
	}
	go s.run()
	return s
}

// Send queues one interval of audio without blocking. It returns false when
// an older queued frame had to be discarded to keep latency bounded.
func (s *AudioSender) Send(buffer AudioBuffer) bool {
	frame := outgoingAudioFrame{buffer: buffer, sequence: s.next}
	s.next = (s.next + s.frameStep) % math.MaxInt32

	select {
	case s.frames <- frame:
		return true
	default:
	}

	// The consumer may have freed capacity since the first select. Only remove
	// a frame if one is still queued; either way, the consumer can only make
	// more room before the replacement send.
	didDrop := false
	select {
	case <-s.frames:
		didDrop = true
	default:
	}
	s.frames <- frame
	if !didDrop {
		return true
	}
	dropped := s.dropped.Add(1)
	if dropped == 1 || dropped%100 == 0 {
		log.Warn("outgoing audio queue congested: dropped %d stale frame(s)", dropped)
	}
	return false
}

// Dropped returns the number of stale frames discarded by Send.
func (s *AudioSender) Dropped() uint64 {
	return s.dropped.Load()
}

// Close finishes the stream. The most recent queued frame is marked as the
// final packet so the receiver can close the talk burst cleanly.
func (s *AudioSender) Close() {
	close(s.frames)
}

func (s *AudioSender) run() {
	previous, ok := <-s.frames
	if !ok {
		return
	}
	for frame := range s.frames {
		if err := s.write(previous.buffer, previous.sequence, false); err != nil {
			log.Error("outgoing audio write failed: %v", err)
		}
		previous = frame
	}
	if err := s.write(previous.buffer, previous.sequence, true); err != nil {
		log.Error("final outgoing audio write failed: %v", err)
	}
}
