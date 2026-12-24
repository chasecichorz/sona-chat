package core

// monitor.go: "Monitor my audio" and "Test my microphone".
//
// Monitor my audio plays your own voice on your output while Sona Chat
// sends it, exactly as the others hear it: the packets as they go to the
// server, after the audio quality, encoded and decoded again (gumbleopenal,
// monitor.go). It is off unless you turn it on, and the choice is kept.
//
// Test my microphone is for when you are not talking, or not connected at
// all: Sona Chat opens the microphone itself, does to it what it does when
// you talk (microphone level, noise suppression, automatic level, mono,
// the audio quality) and plays the result, at the monitor's volume.
// Nothing is sent, so nobody else hears it. Talking ends it.

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"git.stormux.org/storm/barnard/gumble/gumbleopenal"
	"git.stormux.org/storm/barnard/settings"
)

type micTestState struct {
	mu     sync.Mutex
	stream *gumbleopenal.Stream
}

// Monitoring reports whether Monitor my audio is on.
func (c *Core) Monitoring() bool { return c.S.Snapshot().MonitorAudio }

// MonitorVolume is the monitor's volume, 0 to 1.
func (c *Core) MonitorVolume() float32 { return clampVolume(c.S.Snapshot().MonitorVolume) }

func clampVolume(v float32) float32 {
	if v < 0 || math.IsNaN(float64(v)) {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ToggleMonitor turns Monitor my audio on or off.
func (c *Core) ToggleMonitor() bool {
	on := !c.Monitoring()
	c.SetMonitor(on)
	return on
}

// SetMonitor turns Monitor my audio on or off, keeps the choice and says it.
func (c *Core) SetMonitor(on bool) {
	if err := c.S.Update(func(s *settings.Settings) { s.MonitorAudio = on }); err != nil {
		c.line("Could not save Monitor my audio: "+err.Error(), false)
	}
	c.withStream(func(s *gumbleopenal.Stream) { s.SetMonitor(on) })
	if !on {
		c.line("Monitor my audio off", true)
		c.changed()
		return
	}
	c.line("Monitor my audio on"+c.headphonesTip(), true)
	c.changed()
}

// SetMonitorVolume sets the monitor's volume (0 to 1), keeps it and gives
// it back as used.
func (c *Core) SetMonitorVolume(v float32) float32 {
	v = clampVolume(float32(math.Round(float64(v)*100) / 100))
	if err := c.S.Update(func(s *settings.Settings) { s.MonitorVolume = v }); err != nil {
		c.line("Could not save the monitor volume: "+err.Error(), false)
	}
	c.withStream(func(s *gumbleopenal.Stream) { s.SetMonitorGain(v) })
	c.withMicTest(func(s *gumbleopenal.Stream) { s.SetMonitorGain(v) })
	c.changed()
	return v
}

// ChangeMonitorVolume makes the monitor louder or quieter by change (0.1 is
// ten percent) and says the new volume.
func (c *Core) ChangeMonitorVolume(change float32) float32 {
	v := c.SetMonitorVolume(c.MonitorVolume() + change)
	c.line(fmt.Sprintf("Monitor volume %d percent", int(math.Round(float64(v)*100))), true)
	return v
}

// headphonesTip is said once for each output that may be speakers: a
// microphone near speakers hears the monitor again, and it echoes.
func (c *Core) headphonesTip() string {
	snap := c.S.Snapshot()
	output := snap.OutputDevice
	if headphonesLikely(output) {
		return ""
	}
	key := output
	if strings.TrimSpace(key) == "" {
		key = "default"
	}
	if snap.MonitorTipSaidFor == key {
		return ""
	}
	_ = c.S.Update(func(s *settings.Settings) { s.MonitorTipSaidFor = key })
	return ". Headphones are best: from speakers, the microphone hears you again and you get an echo"
}

// headphonesLikely is true when the output's name says it is headphones or
// a headset.
func headphonesLikely(name string) bool {
	name = strings.ToLower(name)
	for _, word := range []string{"headphone", "headset", "earphone", "earbud", "earpod", "airpod", "buds"} {
		if strings.Contains(name, word) {
			return true
		}
	}
	return false
}

// applyMonitor gives a new connection's sound the monitor's settings.
func (c *Core) applyMonitor(s *gumbleopenal.Stream) {
	snap := c.S.Snapshot()
	s.SetMonitorGain(clampVolume(snap.MonitorVolume))
	s.SetMonitor(snap.MonitorAudio)
}

// ---- Test my microphone ----

// MicTesting reports whether Test my microphone is on.
func (c *Core) MicTesting() bool {
	c.test.mu.Lock()
	defer c.test.mu.Unlock()
	return c.test.stream != nil
}

func (c *Core) withMicTest(action func(*gumbleopenal.Stream)) {
	c.test.mu.Lock()
	defer c.test.mu.Unlock()
	if c.test.stream != nil {
		action(c.test.stream)
	}
}

// ToggleMicTest turns Test my microphone on or off.
func (c *Core) ToggleMicTest() {
	c.SetMicTest(!c.MicTesting())
}

// SetMicTest turns Test my microphone on or off and says it.
func (c *Core) SetMicTest(on bool) {
	if !on {
		if c.stopMicTest() {
			c.line("Test my microphone off", true)
		} else {
			c.line("Test my microphone is off", true)
		}
		c.changed()
		return
	}
	// The window's check box follows what really happened (c.changed).
	defer c.changed()
	if c.MicTesting() {
		c.line("Test my microphone is on", true)
		return
	}
	if c.Transmitting() {
		c.line("You are talking now, so the others hear you. To hear yourself while you talk, turn on Monitor my audio", true)
		return
	}
	if err := c.startMicTest(); err != nil {
		c.line("Test my microphone: "+err.Error(), true)
		return
	}
	c.line("Test my microphone on. You hear yourself as the others would; nothing is sent"+c.headphonesTip(), true)
}

func (c *Core) startMicTest() error {
	snap := c.S.Snapshot()
	input, output := snap.InputDevice, snap.OutputDevice
	interval := c.resolve(c.quality()).Interval
	stream, err := gumbleopenal.NewLocal(&input, &output, interval, func() int {
		return c.resolve(c.quality()).DataBytes
	})
	if err != nil {
		return err
	}
	if !stream.HasMicrophone() {
		stream.Destroy()
		return fmt.Errorf("no microphone was found")
	}
	stream.SetMicVolume(snap.MicVolume, false)
	stream.SetSendMono(snap.SendMono)
	stream.SetNoiseProcessor(c.noise)
	stream.SetAGCEnabled(snap.AGCEnabled)
	stream.SetMonitorGain(clampVolume(snap.MonitorVolume))
	if err := stream.StartLocal(&input); err != nil {
		stream.Destroy()
		return err
	}
	c.test.mu.Lock()
	previous := c.test.stream
	c.test.stream = stream
	c.test.mu.Unlock()
	if previous != nil {
		previous.Destroy()
	}
	return nil
}

// stopMicTest ends Test my microphone; false if it was not on.
func (c *Core) stopMicTest() bool {
	c.test.mu.Lock()
	stream := c.test.stream
	c.test.stream = nil
	c.test.mu.Unlock()
	if stream == nil {
		return false
	}
	stream.Destroy()
	return true
}

// endMicTestForTalking ends the test before you talk or send a file: the
// monitor takes over, if it is on.
func (c *Core) endMicTestForTalking() {
	if c.stopMicTest() {
		c.line("Test my microphone off: you are talking", true)
		c.changed()
	}
}

// refreshMicTest starts the test again with a new packet length, so it
// sounds as the new audio quality does. The bitrate needs nothing: the
// test reads it for every packet.
func (c *Core) refreshMicTest() {
	var now time.Duration
	c.withMicTest(func(s *gumbleopenal.Stream) { now = s.LocalInterval() })
	if now == 0 || now == c.resolve(c.quality()).Interval {
		return
	}
	c.stopMicTest()
	if err := c.startMicTest(); err != nil {
		c.line("Test my microphone stopped: "+err.Error(), true)
		c.changed()
	}
}
