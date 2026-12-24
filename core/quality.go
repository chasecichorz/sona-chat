package core

// quality.go: the "Audio quality" setting. The rules are in gumbleutil
// (quality.go); here they are applied to the connection: the bitrate at
// once (the encoder takes the new bitrate from the next packet), the packet
// length when talking or a file starts, and again whenever the server
// changes its limit.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/gumble/gumbleopenal"
	"git.stormux.org/storm/barnard/gumble/gumbleutil"
	"git.stormux.org/storm/barnard/settings"
)

type qualityState struct {
	mu sync.Mutex
	// serverMax is the server's bandwidth limit (bits per second, headers
	// included), 0 while it is not known.
	serverMax int
	// now is what the encoder was last given.
	now gumbleutil.QualityResult
	// intervalLater is true when the packet length waits for the next talk.
	intervalLater bool
}

// QualityInfo is the audio quality as it is now.
type QualityInfo struct {
	Quality gumbleutil.Quality
	gumbleutil.QualityResult
	// ServerMax is the server's bandwidth limit, 0 if not known.
	ServerMax int
	// IntervalLater: a new packet length is used from the next talk.
	IntervalLater bool
	// EncoderBitrate is the bitrate the encoder used for the last packet
	// sent (0 before any); EncoderChannels is 1 or 2 for that packet.
	EncoderBitrate  int
	EncoderChannels int
	Connected       bool
}

// Text is the quality in one sentence for the status.
func (i QualityInfo) Text() string {
	return gumbleutil.Describe(i.Quality, i.QualityResult)
}

// QualityOf is the quality kept in the settings.
func QualityOf(d settings.Data) gumbleutil.Quality {
	choice := gumbleutil.NormalizeChoice(d.AudioQuality)
	if choice == "" {
		choice = gumbleutil.QualityAuto
	}
	interval := d.AudioInterval
	if !gumbleutil.ValidInterval(interval) {
		interval = 0
	}
	return gumbleutil.Quality{Choice: choice, CustomKbps: d.AudioBitrate, Mono: d.SendMono, IntervalMs: interval}
}

func (c *Core) quality() gumbleutil.Quality { return QualityOf(c.S.Snapshot()) }

// resolve applies the rules for the connection's server.
func (c *Core) resolve(q gumbleutil.Quality) gumbleutil.QualityResult {
	c.q.mu.Lock()
	max := c.q.serverMax
	c.q.mu.Unlock()
	return gumbleutil.ResolveQuality(q, max, c.opts.AudioInterval)
}

// applyQuality gives the encoder the bitrate now. The packet length can
// only change while nothing is being sent; otherwise it waits, and the
// bitrate is worked out for the packet length in use. It returns true when
// the packet length waits.
func (c *Core) applyQuality(client *gumble.Client) bool {
	q := c.quality()
	r := c.resolve(q)
	later := false
	if client != nil {
		current := client.Config.AudioInterval
		if r.Interval != current && c.Transmitting() {
			later = true
			now := q
			now.IntervalMs = int(current / time.Millisecond)
			r = c.resolve(now)
		}
		client.SetAudioFormat(r.Interval, r.DataBytes)
	}
	c.withStream(func(s *gumbleopenal.Stream) { s.SetSendMono(q.Mono) })
	c.withMicTest(func(s *gumbleopenal.Stream) { s.SetSendMono(q.Mono) })
	c.q.mu.Lock()
	c.q.now = r
	c.q.intervalLater = later
	c.q.mu.Unlock()
	return later
}

// applyQualityBeforeSending is called before talking or a file starts,
// while nothing is sent: a packet length that waited is used now.
func (c *Core) applyQualityBeforeSending() {
	if c.Transmitting() {
		return
	}
	c.q.mu.Lock()
	waiting := c.q.intervalLater
	c.q.mu.Unlock()
	client := c.Client()
	if client == nil {
		return
	}
	c.applyQuality(client)
	if waiting {
		c.line(c.Quality().Text(), true)
	}
}

// Quality is the audio quality now.
func (c *Core) Quality() QualityInfo {
	q := c.quality()
	c.q.mu.Lock()
	info := QualityInfo{Quality: q, QualityResult: c.q.now, ServerMax: c.q.serverMax, IntervalLater: c.q.intervalLater}
	c.q.mu.Unlock()
	client := c.Client()
	info.Connected = client != nil && c.Connected()
	if !info.Connected {
		info.QualityResult = c.resolve(q)
		info.IntervalLater = false
		return info
	}
	type lastBitrate interface {
		LastBitrate() int
		LastUsed() int64
		Channels() int
	}
	var encoders []lastBitrate
	client.Do(func() {
		for _, e := range []gumble.AudioEncoder{client.AudioEncoder, client.AudioEncoderStereo} {
			if l, ok := e.(lastBitrate); ok {
				encoders = append(encoders, l)
			}
		}
	})
	// The encoder that sent the last packet.
	var latest int64
	for _, e := range encoders {
		if used := e.LastUsed(); used > latest {
			latest = used
			info.EncoderBitrate, info.EncoderChannels = e.LastBitrate(), e.Channels()
		}
	}
	return info
}

// SetQuality keeps a new audio quality in the settings and applies it. It
// says what it did: the bitrate is used at once; a new packet length at
// once too, or, while you talk or a file plays, from the next talk.
func (c *Core) SetQuality(q gumbleutil.Quality) (QualityInfo, error) {
	if c := gumbleutil.NormalizeChoice(q.Choice); c == "" {
		return QualityInfo{}, fmt.Errorf("unknown audio quality %q", q.Choice)
	}
	if q.IntervalMs != 0 && !gumbleutil.ValidInterval(q.IntervalMs) {
		return QualityInfo{}, fmt.Errorf("the packet length is 10, 20, 40 or 60 milliseconds")
	}
	if q.Choice == gumbleutil.QualityCustom {
		q.CustomKbps = gumbleutil.ClampKbps(q.CustomKbps)
	}
	err := c.S.Update(func(s *settings.Settings) {
		s.AudioQuality = gumbleutil.NormalizeChoice(q.Choice)
		if s.AudioQuality == gumbleutil.QualityAuto {
			s.AudioQuality = ""
		}
		if q.CustomKbps > 0 {
			s.AudioBitrate = q.CustomKbps
		}
		s.SendMono = q.Mono
		s.AudioInterval = q.IntervalMs
	})
	later := false
	if client := c.Client(); client != nil && c.Connected() {
		later = c.applyQuality(client)
	} else {
		c.applyQuality(nil)
	}
	info := c.Quality()
	text := info.Text()
	switch {
	case !info.Connected:
		text += ". It is used when you connect"
	case later:
		text += fmt.Sprintf(". The bitrate is used now; the %d millisecond packets from the next time you talk",
			int(c.resolve(q).Interval/time.Millisecond))
	default:
		text += ". Used now"
	}
	c.line(text, true)
	c.refreshMicTest()
	c.changed()
	return info, err
}

// QualityCommand runs the words of a "quality" command (see
// gumbleutil.ParseQualityCommand); with no words it says the quality.
func (c *Core) QualityCommand(args string) {
	if strings.TrimSpace(args) == "" {
		c.line(c.Quality().Text(), true)
		return
	}
	q := c.quality()
	if err := gumbleutil.ParseQualityCommand(args, &q); err != nil {
		c.line("Audio quality: "+err.Error(), true)
		return
	}
	if _, err := c.SetQuality(q); err != nil {
		c.line("Could not save the audio quality: "+err.Error(), false)
	}
}

// serverLimit is the server's bandwidth limit from ServerSync (connect) or
// ServerConfig (a change while connected). The quality follows it, and a
// change from what was known before is said in the log.
func (c *Core) serverLimit(client *gumble.Client, max *int) {
	if max == nil {
		c.applyQuality(client)
		return
	}
	c.q.mu.Lock()
	before := c.q.serverMax
	c.q.serverMax = *max
	c.q.mu.Unlock()
	c.applyQuality(client)
	if before == 0 || before == *max {
		return
	}
	info := c.Quality()
	allowed := gumbleutil.ResolveQuality(gumbleutil.Quality{IntervalMs: int(info.Interval / time.Millisecond)}, *max, info.Interval).Bitrate
	way := "lowered"
	if *max > before {
		way = "raised"
	}
	c.line(fmt.Sprintf("The server %s its limit: at most %d kilobits of sound. %s", way, (allowed+500)/1000, info.Text()), false)
}
