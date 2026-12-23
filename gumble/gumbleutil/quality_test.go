package gumbleutil

import (
	"strings"
	"testing"
	"time"
)

const ms10 = 10 * time.Millisecond

func TestAutomaticIsTodaysAutoBitrate(t *testing.T) {
	for _, max := range []int{72000, 130000, 558000} {
		for _, iv := range []int{10, 20, 40, 60} {
			r := ResolveQuality(Quality{}, max, time.Duration(iv)*time.Millisecond)
			want := ServerDataBytes(max, r.Interval)
			if most, _ := mostBytes(max, iv); want > most {
				want = most
			}
			if r.DataBytes != want || msOf(r.Interval) != iv {
				t.Errorf("auto, server %d, %d ms: %d bytes at %v, want %d", max, iv, r.DataBytes, r.Interval, want)
			}
		}
	}
	// Sona's server (bandwidth=558000) at 10 ms: what AutoBitrate gave.
	if r := ResolveQuality(Quality{}, 558000, ms10); r.DataBytes != 622 || r.Bitrate != 497600 {
		t.Errorf("auto on Sona's server: %+v", r)
	}
	// No limit from the server: gumble's default packet, as before.
	if r := ResolveQuality(Quality{}, 0, ms10); r.DataBytes != 40 {
		t.Errorf("auto without a server limit: %+v", r)
	}
}

func TestFixedChoices(t *testing.T) {
	cases := []struct {
		q    Quality
		kbps int
	}{
		{Quality{Choice: QualityHigh}, 96},
		{Quality{Choice: QualityHigh, Mono: true}, 64},
		{Quality{Choice: QualityMedium}, 48},
		{Quality{Choice: QualityMedium, Mono: true}, 48},
		{Quality{Choice: QualityLow}, 24},
		{Quality{Choice: QualityCustom, CustomKbps: 128}, 128},
		{Quality{Choice: QualityCustom, CustomKbps: 2}, 8},      // Opus's least
		{Quality{Choice: QualityCustom, CustomKbps: 9000}, 480}, // Opus's most, and the packet's
	}
	for _, c := range cases {
		for _, iv := range []int{10, 20, 40, 60} {
			q := c.q
			q.IntervalMs = iv
			r := ResolveQuality(q, 558000, ms10)
			want := c.kbps * 1000
			if c.kbps == 480 {
				// 510 kbps is Opus's most; a packet carries at most 960
				// bytes, and the server allows what it allows.
				most, _ := mostBytes(558000, iv)
				want = bitrateOf(most, iv)
			}
			if r.Bitrate != want || msOf(r.Interval) != iv {
				t.Errorf("%+v: %d bps at %v, want %d at %d ms", q, r.Bitrate, r.Interval, want, iv)
			}
			if r.Limited && c.kbps != 480 {
				t.Errorf("%+v: limited on a roomy server", q)
			}
		}
	}
}

func TestNeverAboveTheServer(t *testing.T) {
	// A server allowing 130 kbps with headers: about 89.6 kbps of sound
	// in 10 ms packets.
	const max = 130000
	auto := ResolveQuality(Quality{}, max, ms10)
	if auto.Bitrate != 89600 || auto.ServerBitrate != 89600 {
		t.Fatalf("auto at 130 kbps: %+v", auto)
	}
	for _, q := range []Quality{
		{Choice: QualityHigh},
		{Choice: QualityCustom, CustomKbps: 300},
		{Choice: QualityCustom, CustomKbps: 95},
	} {
		r := ResolveQuality(q, max, ms10)
		if r.Bitrate != auto.Bitrate || !r.Limited {
			t.Errorf("%+v on a 130 kbps server: %+v", q, r)
		}
		if !strings.Contains(Describe(q, r), "lowered to the server's limit") {
			t.Errorf("%+v: %q does not say it was lowered", q, Describe(q, r))
		}
	}
	for _, q := range []Quality{{Choice: QualityMedium}, {Choice: QualityLow}, {Choice: QualityCustom, CustomKbps: 64}} {
		if r := ResolveQuality(q, max, ms10); r.Limited || r.Bitrate > auto.Bitrate {
			t.Errorf("%+v: %+v", q, r)
		}
	}
	// Every choice, every packet length, many limits: never above.
	for _, max := range []int{8000, 30000, 72000, 130000, 558000, 1000000} {
		for _, c := range QualityChoices {
			for _, iv := range []int{0, 10, 20, 40, 60} {
				for _, mono := range []bool{false, true} {
					q := Quality{Choice: c, CustomKbps: 400, IntervalMs: iv, Mono: mono}
					r := ResolveQuality(q, max, ms10)
					ms := msOf(r.Interval)
					if r.DataBytes > ServerDataBytes(max, r.Interval) {
						t.Errorf("%+v, server %d: %d bytes, the server allows %d", q, max, r.DataBytes, ServerDataBytes(max, r.Interval))
					}
					if r.DataBytes > MaxPacketDataBytes || r.Bitrate > OpusMaxBitrate {
						t.Errorf("%+v, server %d: %+v is more than a packet or Opus takes", q, max, r)
					}
					if !ValidInterval(ms) {
						t.Errorf("%+v: packet length %v", q, r.Interval)
					}
				}
			}
		}
	}
}

func TestHighestPicksLongerPacketsOnlyWhenTheyHelp(t *testing.T) {
	// Roomy server: 10 ms already gives nearly Opus's most.
	r := ResolveQuality(Quality{Choice: QualityHighest}, 558000, ms10)
	if msOf(r.Interval) != 10 || r.Bitrate != 497600 {
		t.Errorf("highest on Sona's server: %+v", r)
	}
	// Tight server: 20 ms packets leave about 101 kbps instead of 89.6.
	r = ResolveQuality(Quality{Choice: QualityHighest}, 130000, ms10)
	if msOf(r.Interval) != 20 || r.Bitrate != 101200 {
		t.Errorf("highest on a 130 kbps server: %+v", r)
	}
	// A packet length the person chose is kept.
	r = ResolveQuality(Quality{Choice: QualityHighest, IntervalMs: 60}, 130000, ms10)
	if msOf(r.Interval) != 60 {
		t.Errorf("highest with 60 ms chosen: %+v", r)
	}
	// Other choices keep the default packet length.
	r = ResolveQuality(Quality{Choice: QualityHigh}, 130000, 20*time.Millisecond)
	if msOf(r.Interval) != 20 {
		t.Errorf("high with the default 20 ms: %+v", r)
	}
}

func TestDescribe(t *testing.T) {
	q := Quality{Choice: QualityHigh}
	got := Describe(q, ResolveQuality(q, 558000, ms10))
	if got != "Audio quality: High, 96 kilobits, stereo, 10 millisecond packets" {
		t.Errorf("Describe: %q", got)
	}
	q = Quality{Choice: QualityAuto, Mono: true}
	got = Describe(q, ResolveQuality(q, 558000, ms10))
	if got != "Audio quality: Automatic, 497.6 kilobits, mono, 10 millisecond packets" {
		t.Errorf("Describe: %q", got)
	}
}

func TestParseQualityCommand(t *testing.T) {
	cases := []struct {
		in   string
		want Quality
		bad  bool
	}{
		{in: "high", want: Quality{Choice: QualityHigh}},
		{in: "Automatic", want: Quality{Choice: QualityAuto}},
		{in: "custom 64", want: Quality{Choice: QualityCustom, CustomKbps: 64}},
		{in: "64", want: Quality{Choice: QualityCustom, CustomKbps: 64}},
		{in: "96kbps", want: Quality{Choice: QualityCustom, CustomKbps: 96}},
		{in: "custom 4000", want: Quality{Choice: QualityCustom, CustomKbps: 510}},
		{in: "mono", want: Quality{Mono: true}},
		{in: "packet 40", want: Quality{IntervalMs: 40}},
		{in: "packet 30", bad: true},
		{in: "custom", bad: true},
		{in: "loud", bad: true},
		{in: "high mono packet 20", want: Quality{Choice: QualityHigh, Mono: true, IntervalMs: 20}},
		{in: "custom 96 stereo packet auto", want: Quality{Choice: QualityCustom, CustomKbps: 96}},
		{in: "high packet", bad: true},
	}
	for _, c := range cases {
		var q Quality
		err := ParseQualityCommand(c.in, &q)
		if (err != nil) != c.bad || (!c.bad && q != c.want) {
			t.Errorf("%q: %+v, %v", c.in, q, err)
		}
	}
	q := Quality{Choice: QualityLow, Mono: true}
	if err := ParseQualityCommand("stereo", &q); err != nil || q.Mono || q.Choice != QualityLow {
		t.Errorf("stereo keeps the choice: %+v %v", q, err)
	}
	// A mistake changes nothing.
	q = Quality{Choice: QualityLow}
	if err := ParseQualityCommand("high packet 33", &q); err == nil || q.Choice != QualityLow {
		t.Errorf("a mistake changed the quality: %+v %v", q, err)
	}
}
