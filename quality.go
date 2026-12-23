package main

// quality.go: terminal Barnard uses the audio quality kept in
// ~/.barnard.toml (AudioQuality, AudioBitrate, SendMono, AudioInterval),
// which Sona Chat's windows set, by the rules in gumbleutil/quality.go.

import (
	"fmt"

	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/gumble/gumbleutil"
)

// barnardQuality is the quality in the settings; -audio-interval, when
// given, is the packet length.
func (b *Barnard) barnardQuality() gumbleutil.Quality {
	choice, kbps, mono, interval := b.UserConfig.GetAudioQuality()
	q := gumbleutil.Quality{Choice: gumbleutil.NormalizeChoice(choice), CustomKbps: kbps, Mono: mono}
	if q.Choice == "" {
		q.Choice = gumbleutil.QualityAuto
	}
	if gumbleutil.ValidInterval(interval) {
		q.IntervalMs = interval
	}
	if b.audioIntervalFlag > 0 {
		q.IntervalMs = int(b.audioIntervalFlag.Milliseconds())
	}
	return q
}

// qualityAtConnect sets the packet length and the bitrate for the server's
// limit (nil: the server did not say).
func (b *Barnard) qualityAtConnect(client *gumble.Client, max *int) {
	b.serverMaxBitrate = 0
	if max != nil {
		b.serverMaxBitrate = *max
	}
	defaultInterval := gumble.AudioDefaultInterval
	if b.audioIntervalFlag > 0 {
		defaultInterval = b.audioIntervalFlag
	}
	r := gumbleutil.ResolveQuality(b.barnardQuality(), b.serverMaxBitrate, defaultInterval)
	client.SetAudioFormat(r.Interval, r.DataBytes)
}

// qualityServerChange follows a new limit while connected: the bitrate
// changes, the packet length in use stays.
func (b *Barnard) qualityServerChange(client *gumble.Client, max *int) {
	if max == nil || *max == b.serverMaxBitrate {
		return
	}
	b.serverMaxBitrate = *max
	q := b.barnardQuality()
	q.IntervalMs = int(client.Config.AudioInterval.Milliseconds())
	r := gumbleutil.ResolveQuality(q, b.serverMaxBitrate, client.Config.AudioInterval)
	client.SetAudioFormat(r.Interval, r.DataBytes)
	b.AddOutputLine(fmt.Sprintf("The server changed its limit. %s", gumbleutil.Describe(q, r)))
}
