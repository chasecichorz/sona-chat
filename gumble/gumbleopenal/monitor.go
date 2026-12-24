package gumbleopenal

// monitor.go: Sona Chat's "Monitor my audio" and "Test my microphone".
//
// Monitor my audio plays what is sent on your own output: the Opus packets
// exactly as they go to the server (gumble's SentAudioListener), decoded
// again. So you hear the audio quality, the microphone level, noise
// suppression and the automatic level as the others hear them, and
// nothing else.
//
// Test my microphone (NewLocal) is the same without a server: the
// microphone is processed as when talking, encoded with the quality's
// bitrate and packet length, decoded and played. Nothing is sent.
//
// The delay is kept small: packets go straight from the sending goroutine
// to a goroutine of the monitor's own (never waiting for the network),
// are decoded at once and queued on an OpenAL source of their own. The
// source starts once monitorStart of sound waits (at least one and a half
// packets), enough to ride over the jitter of capture and of OpenAL's own
// mixing (one mixing period is about 21 ms). Each time it runs dry while
// you talk (a busy computer), it waits 10 ms more, up to monitorStartMost.
// It never holds more than its start and monitorRoom: packets that would
// make the delay grow are left out.

import (
	"encoding/binary"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"git.stormux.org/storm/barnard/gumble/go-openal/openal"
	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/gumble/opus"
	"git.stormux.org/storm/barnard/log"
)

const (
	// monitorStart is how much sound the monitor waits for before it
	// starts to play (and again after it ran dry), at first.
	monitorStart = 30 * time.Millisecond
	// monitorStartStep is added each time it ran dry while you talked, up
	// to monitorStartMost.
	monitorStartStep = 10 * time.Millisecond
	monitorStartMost = 100 * time.Millisecond
	// monitorRoom is how much more than its start it may hold; more is
	// left out.
	monitorRoom = 60 * time.Millisecond
	// monitorBuffers OpenAL buffers: the most it holds (160 ms) in 10 ms packets, and more.
	monitorBuffers = 24
	// monitorQueue packets wait for the monitor goroutine at most.
	monitorQueue = 16
)

// monitorPacket is one packet for the monitor. data nil with final is the
// end of a talk burst (play what waits); data nil without final empties
// the monitor at once (turned off).
type monitorPacket struct {
	data  []byte
	final bool
}

type monitor struct {
	on   atomic.Bool
	gain atomic.Uint32 // float32 bits

	mu     sync.RWMutex
	in     chan monitorPacket
	closed bool
	done   chan struct{}

	// The render thread's own.
	source    *openal.Source
	free      openal.Buffers
	durations []time.Duration // of the queued buffers, oldest first
	dropped   uint64
	raw       [maxBufferSize]byte

	// For tests and the log: packets played and left out, and how often
	// the monitor ran dry in the middle of a talk burst.
	played atomic.Uint64
	skips  atomic.Uint64
	dry    atomic.Uint64
	ending bool          // the last packet of a burst was queued
	start  time.Duration // what it waits for now (0: monitorStart)
	need   time.Duration // the same, at least 1.5 of the last packet
}

// SetMonitor turns Monitor my audio on or off for this stream. Turned off,
// what still waits is not played.
func (s *Stream) SetMonitor(on bool) {
	if s.mon.on.Swap(on) && !on {
		s.monitorSend(monitorPacket{})
	}
}

// Monitoring reports whether Monitor my audio is on for this stream.
func (s *Stream) Monitoring() bool { return s.mon.on.Load() }

// SetMonitorGain is the monitor's volume, 0 to 1.
func (s *Stream) SetMonitorGain(gain float32) {
	if gain < 0 {
		gain = 0
	}
	if gain > 1 {
		gain = 1
	}
	s.mon.gain.Store(math.Float32bits(gain))
}

// MonitorGain is the monitor's volume, 0 to 1.
func (s *Stream) MonitorGain() float32 { return math.Float32frombits(s.mon.gain.Load()) }

// MonitorPlayed is the number of packets the monitor played, the number it
// left out to keep the delay small, and how often it ran dry while you
// talked (each is a short gap).
func (s *Stream) MonitorPlayed() (played, skipped, dry uint64) {
	return s.mon.played.Load(), s.mon.skips.Load(), s.mon.dry.Load()
}

// MonitorPacket is gumble's SentAudioListener: one packet as it is sent.
func (s *Stream) MonitorPacket(data []byte, final bool) {
	if !s.mon.on.Load() {
		return
	}
	s.monitorSend(monitorPacket{data: data, final: final})
}

func (s *Stream) monitorSend(p monitorPacket) {
	s.mon.mu.RLock()
	defer s.mon.mu.RUnlock()
	if s.mon.closed || s.mon.in == nil {
		return
	}
	select {
	case s.mon.in <- p:
	default:
		// The monitor is behind: this packet is not heard, the sending
		// never waits for it.
		s.mon.skips.Add(1)
	}
}

func (s *Stream) startMonitor() {
	s.mon.gain.Store(math.Float32bits(1))
	s.mon.in = make(chan monitorPacket, monitorQueue)
	s.mon.done = make(chan struct{})
	go s.monitorRoutine(s.mon.in, s.mon.done)
}

// stopMonitor ends the monitor goroutine; it frees its OpenAL source and
// buffers through the renderer, so it is called while the renderer runs.
func (s *Stream) stopMonitor() {
	s.mon.mu.Lock()
	if s.mon.closed || s.mon.in == nil {
		s.mon.mu.Unlock()
		return
	}
	s.mon.closed = true
	close(s.mon.in)
	s.mon.mu.Unlock()
	select {
	case <-s.mon.done:
	case <-time.After(destroyDrainTimeout):
		log.Warn("monitor: timed out waiting for the monitor to stop")
	}
}

func (s *Stream) monitorRoutine(in <-chan monitorPacket, done chan struct{}) {
	defer close(done)
	decoder := opus.Codec.NewDecoder()
	for p := range in {
		if p.data == nil {
			decoder.Reset()
			if p.final {
				s.render(func() { s.monitorQueue(nil, true) })
			} else {
				s.render(s.monitorEmpty)
			}
			continue
		}
		pcm, err := decoder.Decode(p.data, gumble.AudioMaximumFrameSize)
		if err != nil || len(pcm) == 0 {
			log.Debug("monitor: a packet could not be decoded: %v", err)
			continue
		}
		s.render(func() { s.monitorQueue(pcm, p.final) })
		if p.final {
			decoder.Reset()
		}
	}
	s.render(func() {
		s.monitorEmpty()
		if s.mon.source != nil {
			s.mon.source.Delete()
			s.mon.source = nil
		}
		if len(s.mon.free) > 0 {
			s.mon.free.Delete()
			s.mon.free = nil
		}
	})
}

func (m *monitor) queued() time.Duration {
	var d time.Duration
	for _, x := range m.durations {
		d += x
	}
	return d
}

// monitorQueue (on the render thread) queues decoded stereo sound. final
// plays what waits even when it is less than monitorStart.
func (s *Stream) monitorQueue(pcm []int16, final bool) {
	m := &s.mon
	if m.source == nil {
		if pcm == nil {
			return
		}
		source := openal.NewSource()
		// Your left stays left and your right right.
		source.SetDirectChannels(true)
		m.source = &source
		m.free = openal.NewBuffers(monitorBuffers)
	}
	source := m.source
	source.SetGain(m.gainValue())
	if n := source.BuffersProcessed(); n > 0 {
		done := make(openal.Buffers, n)
		source.UnqueueBuffers(done)
		m.free = append(m.free, done...)
		if int(n) < len(m.durations) {
			m.durations = m.durations[n:]
		} else {
			m.durations = nil
		}
	}
	if m.start == 0 {
		m.start = monitorStart
	}
	state := source.State()
	if state == openal.Stopped {
		if !m.ending && pcm != nil {
			m.dry.Add(1)
			if m.start < monitorStartMost {
				m.start += monitorStartStep
				log.Debug("monitor: ran dry while talking; it waits for %v from now on", m.start)
			}
		}
		// A stopped source counts every buffer queued to it as played:
		// back to its first state, so the next ones wait to be played.
		source.Rewind()
	}
	if final {
		m.ending = true
	} else if pcm != nil {
		m.ending = false
	}
	playing := state == openal.Playing
	need := m.start
	if pcm != nil {
		frames := len(pcm) / gumble.AudioChannels
		length := time.Duration(frames) * time.Second / gumble.AudioSampleRate
		if long := length + length/2; long > need {
			need = long
		}
		m.need = need
		switch {
		case m.queued()+length > need+monitorRoom && playing:
			// Capture ran ahead of the output: keep the delay, leave this out.
			m.skips.Add(1)
			m.dropped++
			if m.dropped == 1 || m.dropped%100 == 0 {
				log.Debug("monitor: %d packets left out to keep the delay small", m.dropped)
			}
		case len(m.free) == 0 || len(pcm)*2 > len(m.raw):
			m.skips.Add(1)
		default:
			n := 0
			for _, v := range pcm {
				binary.LittleEndian.PutUint16(m.raw[n:], uint16(v))
				n += 2
			}
			last := len(m.free) - 1
			buffer := m.free[last]
			m.free = m.free[:last]
			buffer.SetData(openal.FormatStereo16, m.raw[:n], gumble.AudioSampleRate)
			source.QueueBuffer(buffer)
			m.durations = append(m.durations, length)
			m.played.Add(1)
		}
	}
	if m.need > need {
		need = m.need
	}
	if !playing && len(m.durations) > 0 && (final || m.queued() >= need) {
		source.Play()
	}
	if n := m.played.Load(); n%200 == 1 || final {
		log.Debug("monitor: played=%d left out=%d dry=%d waiting=%v start=%v state=%s final=%v gain=%.2f",
			n, m.skips.Load(), m.dry.Load(), m.queued(), need, source.State(), final, m.gainValue())
	}
}

// monitorEmpty (on the render thread) stops the monitor and drops what waits.
func (s *Stream) monitorEmpty() {
	m := &s.mon
	if m.source == nil {
		return
	}
	m.source.Stop()
	if n := m.source.BuffersQueued(); n > 0 {
		done := make(openal.Buffers, n)
		m.source.UnqueueBuffers(done)
		m.free = append(m.free, done...)
	}
	m.source.Rewind()
	m.durations = nil
	m.ending = true
}

func (m *monitor) gainValue() float32 { return math.Float32frombits(m.gain.Load()) }

// ---- Test my microphone ----

// NewLocal opens the microphone and the output for Test my microphone: a
// stream with no connection. StartLocal starts it: what the microphone
// hears is processed as when talking (SetMicVolume, SetNoiseProcessor,
// SetAGCEnabled, SetSendMono), encoded as Opus with the packet length
// interval and dataBytes() bytes a packet (the audio quality's), decoded
// again and played with the monitor's volume. Nothing is sent anywhere.
// Without a microphone it is ErrNoMicrophone, and no output is opened.
func NewLocal(inputDevice, outputDevice *string, interval time.Duration, dataBytes func() int) (*Stream, error) {
	if interval <= 0 {
		interval = gumble.AudioDefaultInterval
	}
	frames := int(int64(gumble.AudioSampleRate) * int64(interval) / int64(time.Second))
	s, err := newStream(nil, frames, inputDevice, outputDevice, false, true)
	if err != nil {
		return nil, err
	}
	s.localInterval = interval
	s.localDataBytes = dataBytes
	s.mon.on.Store(true)
	return s, nil
}

// StartLocal starts Test my microphone on a stream made by NewLocal.
func (s *Stream) StartLocal(inputDevice *string) error {
	if s.client != nil {
		return ErrState
	}
	return s.StartSource(inputDevice)
}

// LocalInterval is the packet length of a NewLocal stream.
func (s *Stream) LocalInterval() time.Duration { return s.localInterval }

// frameSender takes the processed microphone, one packet at a time: the
// connection's AudioSender, or localSender for Test my microphone.
type frameSender interface {
	Send(buffer gumble.AudioBuffer) bool
	Close()
}

// localSender encodes as gumble does for the server (a mono VoIP encoder,
// a stereo one for stereo) and gives the packets to the monitor.
type localSender struct {
	s         *Stream
	frameSize int
	mono      gumble.AudioEncoder
	stereo    gumble.AudioEncoder
}

func newLocalSender(s *Stream, frameSize int) *localSender {
	return &localSender{s: s, frameSize: frameSize, mono: opus.Codec.NewEncoder(), stereo: opus.NewStereoEncoder()}
}

func (l *localSender) Send(buffer gumble.AudioBuffer) bool {
	encoder := l.mono
	if len(buffer) == l.frameSize*gumble.AudioChannels {
		encoder = l.stereo
	}
	bytes := gumble.AudioDefaultDataBytes
	if l.s.localDataBytes != nil {
		if n := l.s.localDataBytes(); n > 0 {
			bytes = n
		}
	}
	raw, err := encoder.Encode(buffer, len(buffer), bytes)
	if err != nil || len(raw) == 0 {
		return true
	}
	l.s.MonitorPacket(raw, false)
	return true
}

func (l *localSender) Close() {
	l.mono.Reset()
	l.stereo.Reset()
	l.s.MonitorPacket(nil, true)
}
