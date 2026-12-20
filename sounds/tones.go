// Package sounds makes Barnard's event sounds and plays them through OpenAL.
//
// Barnard plays its event sounds with extras/barnard-sound.sh, which asks
// sox to make each tone. This package makes the same tones in Go (the same
// frequencies, lengths, repeats and fades), so no sox is needed.
package sounds

import "math"

const sampleRate = 48000

// tone is a mono sound in the range -1..1.
type tone []float64

func samples(seconds float64) int { return int(math.Round(seconds * sampleRate)) }

// sines adds sine waves of fixed frequencies.
func sines(seconds float64, freqs ...float64) tone {
	t := make(tone, samples(seconds))
	for i := range t {
		x := float64(i) / sampleRate
		for _, f := range freqs {
			t[i] += math.Sin(2 * math.Pi * f * x)
		}
	}
	return t
}

// sweep is a sine whose frequency moves in a straight line from one to the
// other, like sox's "sin F1:F2".
func sweep(seconds, from, to float64) tone {
	t := make(tone, samples(seconds))
	phase := 0.0
	for i := range t {
		f := from + (to-from)*float64(i)/float64(len(t))
		phase += 2 * math.Pi * f / sampleRate
		t[i] = math.Sin(phase)
	}
	return t
}

// pluck is a plucked string: a tone that dies away, like sox's "pl".
func pluck(seconds float64, freqs ...float64) tone {
	t := make(tone, samples(seconds))
	for i := range t {
		x := float64(i) / sampleRate
		decay := math.Exp(-x * 40)
		for _, f := range freqs {
			t[i] += decay * (math.Sin(2*math.Pi*f*x) + 0.3*math.Sin(4*math.Pi*f*x))
		}
	}
	return t
}

func silence(seconds float64) tone { return make(tone, samples(seconds)) }

func join(parts ...tone) tone {
	var out tone
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// repeat plays t once and then n more times, like sox's "repeat n".
func repeat(t tone, n int) tone {
	out := make(tone, 0, len(t)*(n+1))
	for i := 0; i <= n; i++ {
		out = append(out, t...)
	}
	return out
}

// norm scales the loudest sample to the given level in dB (sox "norm").
func norm(t tone, db float64) tone {
	peak := 0.0
	for _, v := range t {
		peak = math.Max(peak, math.Abs(v))
	}
	if peak == 0 {
		return t
	}
	gain := math.Pow(10, db/20) / peak
	out := make(tone, len(t))
	for i, v := range t {
		out[i] = v * gain
	}
	return out
}

// fade cuts the sound to length seconds and fades the last out seconds
// away (sox "fade p 0 length out", a parabolic fade).
func fade(t tone, length, out float64) tone {
	n := samples(length)
	if n < len(t) {
		t = t[:n]
	}
	fadeLen := samples(out)
	res := append(tone(nil), t...)
	for i := 0; i < fadeLen && i < len(res); i++ {
		pos := len(res) - 1 - i
		x := float64(i) / float64(fadeLen)
		res[pos] *= 1 - (1-x)*(1-x)
	}
	return res
}

// ramp softens the first and last few milliseconds, so tones do not click.
func ramp(t tone) tone {
	n := samples(0.003)
	res := append(tone(nil), t...)
	for i := 0; i < n && i < len(res)/2; i++ {
		g := float64(i) / float64(n)
		res[i] *= g
		res[len(res)-1-i] *= g
	}
	return res
}

func noteHz(semitonesFromA4 float64) float64 { return 440 * math.Pow(2, semitonesFromA4/12) }

var (
	e5 = noteHz(7)  // 659.3 Hz
	g6 = noteHz(22) // 1568 Hz
)

// Tone returns the sound for one of Barnard's events, or nil for events that
// have no sound (as in barnard-sound.sh).
func Tone(event, what string) []float64 {
	switch event {
	case "connect":
		return repeat(join(norm(pluck(0.05, 1050, 1100), -3), silence(0.05)), 1)
	case "disconnect":
		return fade(repeat(join(norm(ramp(sines(0.1, 350, 440)), -4), silence(0.1)), 10), 1, 0.5)
	case "join":
		return fade(repeat(join(norm(ramp(sines(0.04, 1400, 2060, 2450, 2600)), -8), silence(0.02)), 25), 0.75, 0.5)
	case "leave":
		beep := norm(ramp(sines(0.5, 480, 620)), -8)
		return join(beep, silence(0.5), beep)
	case "micdown":
		return norm(ramp(sweep(0.25, g6, e5)), -8)
	case "micup":
		return norm(ramp(sweep(0.25, e5, g6)), -8)
	case "msg":
		a := sweep(0.3, 1290, 1490)
		b := sweep(0.3, 1494, 1294)
		for i := range a {
			a[i] += b[i]
		}
		return norm(ramp(a), -8)
	case "pm":
		return norm(ramp(sines(0.5, 440, 480)), -8)
	case "status":
		if what == "transmitting" {
			return repeat(join(norm(ramp(sines(0.025, 1700, 2200)), -12), silence(0.025)), 4)
		}
		return join(
			norm(ramp(sines(0.25, 913.8)), -15), silence(0.05),
			norm(ramp(sines(0.25, 1370.6)), -15), silence(0.05),
			norm(ramp(sines(0.35, 1776.7)), -15))
	}
	return nil
}

// PCM turns a sound into 16-bit stereo samples (the same on both sides) at
// the given volume (0 to 1).
func PCM(t []float64, volume float64) []byte {
	out := make([]byte, len(t)*4)
	for i, v := range t {
		s := v * volume * 32767
		if s > 32767 {
			s = 32767
		} else if s < -32768 {
			s = -32768
		}
		u := uint16(int16(s))
		out[i*4] = byte(u)
		out[i*4+1] = byte(u >> 8)
		out[i*4+2] = byte(u)
		out[i*4+3] = byte(u >> 8)
	}
	return out
}
