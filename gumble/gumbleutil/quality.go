package gumbleutil

// quality.go: the rules for the bitrate of what you send (Sona Chat's
// "Audio quality" setting). AutoBitrate (bitrate.go) is the Automatic choice
// on its own; the other choices are a bitrate of their own, never above what
// the server allows.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"git.stormux.org/storm/barnard/gumble/gumble"
)

// The choices of audio quality, as kept in the settings files.
const (
	QualityAuto    = "auto"
	QualityHighest = "highest"
	QualityHigh    = "high"
	QualityMedium  = "medium"
	QualityLow     = "low"
	QualityCustom  = "custom"
)

// QualityChoices are the choices, in the order a window lists them.
var QualityChoices = []string{QualityAuto, QualityHighest, QualityHigh, QualityMedium, QualityLow, QualityCustom}

// The bitrates of the fixed choices, in bits per second.
const (
	HighStereoBitrate = 96000
	HighMonoBitrate   = 64000
	MediumBitrate     = 48000
	LowBitrate        = 24000
)

// Opus's own limits, as Sona Chat's encoder uses them (opus.go never sets
// less than 8 kbps).
const (
	OpusMinBitrate = 8000
	OpusMaxBitrate = 510000
)

// MaxPacketDataBytes keeps one audio packet within what a Mumble server
// takes over UDP (1024 bytes, encrypted, with Mumble's own header).
const MaxPacketDataBytes = 960

// AudioIntervals are the packet lengths Mumble allows, in milliseconds.
var AudioIntervals = []int{10, 20, 40, 60}

// Quality is the person's choice.
type Quality struct {
	Choice     string // one of QualityChoices; "" is QualityAuto
	CustomKbps int    // for QualityCustom
	Mono       bool   // send one channel even from a stereo microphone or file
	IntervalMs int    // 10, 20, 40 or 60; 0 is automatic
}

// QualityResult is what the encoder is given.
type QualityResult struct {
	Interval  time.Duration
	DataBytes int // gumble.Config.AudioDataBytes
	Bitrate   int // bits per second of Opus data: DataBytes at Interval
	// ServerBitrate is the most the server allows at Interval, in bits per
	// second of Opus data; 0 when the server did not say.
	ServerBitrate int
	// Limited is true when the server's limit (or a packet's size) made the
	// bitrate lower than the choice asks for.
	Limited bool
}

// NormalizeChoice turns what a person or a settings file says into one of
// QualityChoices ("" for something unknown).
func NormalizeChoice(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "auto", "automatic", "default":
		return QualityAuto
	case "highest", "max", "maximum", "best":
		return QualityHighest
	case "high":
		return QualityHigh
	case "medium", "normal":
		return QualityMedium
	case "low":
		return QualityLow
	case "custom":
		return QualityCustom
	}
	return ""
}

// ValidInterval reports whether ms is a packet length Mumble allows.
func ValidInterval(ms int) bool {
	for _, v := range AudioIntervals {
		if v == ms {
			return true
		}
	}
	return false
}

// ClampKbps keeps a custom bitrate within Opus's limits.
func ClampKbps(kbps int) int {
	if kbps < OpusMinBitrate/1000 {
		return OpusMinBitrate / 1000
	}
	if kbps > OpusMaxBitrate/1000 {
		return OpusMaxBitrate / 1000
	}
	return kbps
}

// ServerDataBytes is AutoBitrate's rule: the most Opus bytes per packet that
// stay within the server's bandwidth limit (bits per second, packet headers
// included), at least 10.
func ServerDataBytes(maximumBitrate int, interval time.Duration) int {
	const (
		safety   = 5
		minBytes = 10
	)
	if interval <= 0 {
		interval = gumble.AudioDefaultInterval
	}
	dataBytes := (maximumBitrate / (8 * (int(time.Second/interval) + safety))) - 32 - 10
	if dataBytes < minBytes {
		dataBytes = minBytes
	}
	return dataBytes
}

func bytesFor(bitrate int, ms int) int { return bitrate * ms / 8000 }
func bitrateOf(bytes int, ms int) int  { return bytes * 8000 / ms }
func msOf(interval time.Duration) int  { return int(interval / time.Millisecond) }
func durationOf(ms int) time.Duration  { return time.Duration(ms) * time.Millisecond }

// mostBytes is the most a packet at ms may carry: the server's limit, a
// packet's size and Opus's highest bitrate. serverMax 0 is no known limit.
func mostBytes(serverMax int, ms int) (bytes int, server int) {
	most := bytesFor(OpusMaxBitrate, ms)
	if most > MaxPacketDataBytes {
		most = MaxPacketDataBytes
	}
	if serverMax > 0 {
		s := ServerDataBytes(serverMax, durationOf(ms))
		server = bitrateOf(s, ms)
		if s < most {
			most = s
		}
	}
	return most, server
}

// ResolveQuality applies the rules: the choice's bitrate, never more than
// the server allows (serverMax, its bandwidth limit in bits per second; 0 if
// it did not say) or a packet can carry, never less than Opus's least.
// defaultInterval is the packet length when the choice leaves it automatic.
func ResolveQuality(q Quality, serverMax int, defaultInterval time.Duration) QualityResult {
	choice := NormalizeChoice(q.Choice)
	if choice == "" {
		choice = QualityAuto
	}
	ms := msOf(defaultInterval)
	if !ValidInterval(ms) {
		ms = 10
	}
	if ValidInterval(q.IntervalMs) {
		ms = q.IntervalMs
	} else if choice == QualityHighest {
		// Longer packets carry less header for each second of sound, so
		// with a tight server limit they leave more room for the sound. A
		// longer packet is taken only when it gives at least a tenth more,
		// since it also adds delay.
		best, bestMs := 0, ms
		for _, cand := range AudioIntervals {
			b, _ := mostBytes(serverMax, cand)
			rate := bitrateOf(b, cand)
			if best == 0 || rate*10 > best*11 {
				best, bestMs = rate, cand
			}
		}
		ms = bestMs
	}

	most, server := mostBytes(serverMax, ms)
	var want int // bytes per packet
	switch choice {
	case QualityAuto:
		if serverMax > 0 {
			want = ServerDataBytes(serverMax, durationOf(ms))
		} else {
			// The server said nothing: gumble's own default, as before.
			want = gumble.AudioDefaultDataBytes * ms / 10
		}
	case QualityHighest:
		want = most
	case QualityHigh:
		if q.Mono {
			want = bytesFor(HighMonoBitrate, ms)
		} else {
			want = bytesFor(HighStereoBitrate, ms)
		}
	case QualityMedium:
		want = bytesFor(MediumBitrate, ms)
	case QualityLow:
		want = bytesFor(LowBitrate, ms)
	case QualityCustom:
		want = bytesFor(ClampKbps(q.CustomKbps)*1000, ms)
	}
	least := bytesFor(OpusMinBitrate, ms)
	if want < least {
		want = least
	}
	limited := false
	if want > most {
		want = most
		limited = choice != QualityAuto && choice != QualityHighest
	}
	if want < 1 {
		want = 1
	}
	return QualityResult{
		Interval:      durationOf(ms),
		DataBytes:     want,
		Bitrate:       bitrateOf(want, ms),
		ServerBitrate: server,
		Limited:       limited,
	}
}

// ChoiceName is a choice in plain words, for status lines.
func ChoiceName(choice string) string {
	switch NormalizeChoice(choice) {
	case QualityHighest:
		return "Highest"
	case QualityHigh:
		return "High"
	case QualityMedium:
		return "Medium"
	case QualityLow:
		return "Low"
	case QualityCustom:
		return "Custom"
	}
	return "Automatic"
}

// ChoiceLabel is a choice as a window lists it.
func ChoiceLabel(choice string) string {
	switch NormalizeChoice(choice) {
	case QualityHighest:
		return "Highest: the most the server allows, with longer packets if that helps"
	case QualityHigh:
		return "High: about 96 kilobits in stereo, 64 in mono"
	case QualityMedium:
		return "Medium: about 48 kilobits"
	case QualityLow:
		return "Low: about 24 kilobits, saves data on a weak connection"
	case QualityCustom:
		return "Custom: a number of kilobits you choose"
	}
	return "Automatic: the best the server allows (the usual)"
}

// IntervalLabel is a packet length in plain words; 0 is automatic.
func IntervalLabel(ms int) string {
	switch ms {
	case 10:
		return "10 milliseconds: the shortest delay"
	case 20:
		return "20 milliseconds"
	case 40:
		return "40 milliseconds: saves some data"
	case 60:
		return "60 milliseconds: saves the most data, the longest delay"
	}
	return "Automatic: 10 milliseconds, or what Highest picks"
}

// Describe is the quality in one sentence, for example
// "Audio quality: High, 96 kilobits, stereo, 10 millisecond packets".
func Describe(q Quality, r QualityResult) string {
	channels := "stereo"
	if q.Mono {
		channels = "mono"
	}
	text := fmt.Sprintf("Audio quality: %s, %s kilobits, %s, %d millisecond packets",
		ChoiceName(q.Choice), kbpsText(r.Bitrate), channels, msOf(r.Interval))
	if r.Limited {
		text += ", lowered to the server's limit"
	}
	return text
}

// kbpsText is a bitrate in kilobits, with one decimal only when it has one.
func kbpsText(bitrate int) string {
	tenths := (bitrate + 50) / 100
	if tenths%10 == 0 {
		return strconv.Itoa(tenths / 10)
	}
	return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
}

// ParseQualityCommand reads the words of a "quality" command, as the
// control link and the command pipe take them, and changes q:
//
//	quality auto|highest|high|medium|low      a choice
//	quality custom 64   or   quality 64       a bitrate in kilobits
//	quality stereo|mono                       how to send
//	quality packet 10|20|40|60|auto           the packet length
//
// Several can be given at once, for example "quality high mono packet 20".
// It returns an error in plain words for anything else, and then leaves q
// as it was.
func ParseQualityCommand(args string, q *Quality) error {
	words := strings.Fields(strings.ToLower(args))
	next := *q
	parseKbps := func(s string) (int, bool) {
		s = strings.TrimSuffix(strings.TrimSuffix(s, "kbps"), "k")
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return 0, false
		}
		return ClampKbps(n), true
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		var arg string
		if i+1 < len(words) {
			arg = words[i+1]
		}
		switch {
		case w == "stereo":
			next.Mono = false
		case w == "mono":
			next.Mono = true
		case w == "packet" || w == "frame" || w == "interval":
			v := strings.TrimSuffix(arg, "ms")
			if NormalizeChoice(v) == QualityAuto && v != "" {
				next.IntervalMs = 0
			} else if n, err := strconv.Atoi(v); err == nil && ValidInterval(n) {
				next.IntervalMs = n
			} else {
				return fmt.Errorf("the packet length is 10, 20, 40 or 60 milliseconds, or auto")
			}
			i++
		case w == "custom":
			if n, ok := parseKbps(arg); ok {
				next.Choice, next.CustomKbps = QualityCustom, n
				i++
			} else if next.CustomKbps > 0 {
				next.Choice = QualityCustom
			} else {
				return fmt.Errorf("say the number of kilobits, %d to %d, for example quality custom 64", OpusMinBitrate/1000, OpusMaxBitrate/1000)
			}
		default:
			if c := NormalizeChoice(w); c != "" {
				next.Choice = c
			} else if n, ok := parseKbps(w); ok {
				next.Choice, next.CustomKbps = QualityCustom, n
			} else {
				return fmt.Errorf("quality takes auto, highest, high, medium, low, custom and a number of kilobits, stereo, mono, or packet and a length")
			}
		}
	}
	*q = next
	return nil
}
