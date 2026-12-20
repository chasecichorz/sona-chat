package fileplayback

// Native decoding, so that common files play without ffmpeg. This matters on
// Windows, where ffmpeg is usually not installed. WAV, FLAC and Ogg Vorbis
// are decoded in Go; anything else (and every URL) still goes to ffmpeg.
// The decoders keep the file's own left and right channels, so a stereo
// file is sent in stereo.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"

	"git.stormux.org/storm/barnard/gumble/gumble"
)

// frameSource yields stereo frames (left, right) in the range -1..1 at the
// file's own sample rate.
type frameSource interface {
	ReadFrames(dst [][2]float32) (int, error)
	SampleRate() int
	Close() error
}

// NativeFormat reports whether a file can be played without ffmpeg.
func NativeFormat(filename string) bool {
	if strings.Contains(filename, "://") {
		return false
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".wav", ".wave", ".flac", ".ogg", ".oga":
		return true
	}
	return false
}

// openNative opens a file as 48 kHz stereo signed 16-bit little-endian PCM,
// the same stream ffmpeg would give the player.
func openNative(filename string) (io.ReadCloser, error) {
	var src frameSource
	var err error
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".wav", ".wave":
		src, err = openWAV(filename)
	case ".flac":
		src, err = openFLAC(filename)
	case ".ogg", ".oga":
		src, err = openVorbis(filename)
	default:
		return nil, fmt.Errorf("%s: this file type needs ffmpeg", filepath.Base(filename))
	}
	if err != nil {
		return nil, err
	}
	return &pcmReader{src: newResampler(src, gumble.AudioSampleRate)}, nil
}

// pcmReader turns frames into s16le bytes.
type pcmReader struct {
	src     frameSource
	frames  [][2]float32
	pending []byte
	err     error
}

func (r *pcmReader) Read(p []byte) (int, error) {
	for len(r.pending) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		if r.frames == nil {
			r.frames = make([][2]float32, 1024)
		}
		n, err := r.src.ReadFrames(r.frames)
		if n > 0 {
			buf := make([]byte, n*4)
			for i := 0; i < n; i++ {
				binary.LittleEndian.PutUint16(buf[i*4:], uint16(toInt16(r.frames[i][0])))
				binary.LittleEndian.PutUint16(buf[i*4+2:], uint16(toInt16(r.frames[i][1])))
			}
			r.pending = buf
		}
		if err != nil {
			r.err = err
		} else if n == 0 {
			r.err = io.ErrNoProgress
		}
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	return n, nil
}

func (r *pcmReader) Close() error { return r.src.Close() }

func toInt16(v float32) int16 {
	s := math.Round(float64(v) * 32767)
	if s > 32767 {
		return 32767
	}
	if s < -32768 {
		return -32768
	}
	return int16(s)
}

// resampler converts to the target rate by linear interpolation. Linear
// interpolation is plain but keeps each channel apart, which is what counts.
type resampler struct {
	src    frameSource
	ratio  float64 // source frames per output frame
	buf    [][2]float32
	have   int
	pos    float64
	err    error
	target int
}

func newResampler(src frameSource, target int) frameSource {
	if src.SampleRate() == target || src.SampleRate() <= 0 {
		return src
	}
	return &resampler{src: src, ratio: float64(src.SampleRate()) / float64(target), target: target}
}

func (r *resampler) SampleRate() int { return r.target }
func (r *resampler) Close() error    { return r.src.Close() }

func (r *resampler) fill() {
	// Keep the frame under pos and the one after it in the buffer.
	drop := int(r.pos)
	if drop > 0 && drop <= r.have {
		copy(r.buf, r.buf[drop:r.have])
		r.have -= drop
		r.pos -= float64(drop)
	}
	if r.buf == nil {
		r.buf = make([][2]float32, 4096)
	}
	for r.have < len(r.buf) && r.err == nil {
		n, err := r.src.ReadFrames(r.buf[r.have:])
		r.have += n
		if err != nil {
			r.err = err
		}
		if n == 0 && err == nil {
			r.err = io.ErrNoProgress
		}
	}
}

func (r *resampler) ReadFrames(dst [][2]float32) (int, error) {
	n := 0
	for n < len(dst) {
		i := int(r.pos)
		if i+1 >= r.have {
			if r.err != nil {
				if n == 0 {
					return 0, r.err
				}
				return n, nil
			}
			r.fill()
			continue
		}
		f := float32(r.pos - float64(i))
		a, b := r.buf[i], r.buf[i+1]
		dst[n][0] = a[0] + (b[0]-a[0])*f
		dst[n][1] = a[1] + (b[1]-a[1])*f
		n++
		r.pos += r.ratio
	}
	return n, nil
}

// ---- WAV ----

type wavSource struct {
	f          *os.File
	r          io.Reader
	rate       int
	channels   int
	bits       int
	float      bool
	frameBytes int
	raw        []byte
}

func openWAV(filename string) (frameSource, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	w, err := parseWAV(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", filepath.Base(filename), err)
	}
	w.f = f
	return w, nil
}

var errNotWAV = errors.New("not a WAV file this player understands")

func parseWAV(r io.Reader) (*wavSource, error) {
	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, errNotWAV
	}
	if string(header[0:4]) != "RIFF" || string(header[8:12]) != "WAVE" {
		return nil, errNotWAV
	}
	w := &wavSource{}
	gotFormat := false
	for {
		var chunk [8]byte
		if _, err := io.ReadFull(r, chunk[:]); err != nil {
			return nil, errNotWAV
		}
		id := string(chunk[0:4])
		size := int64(binary.LittleEndian.Uint32(chunk[4:8]))
		switch id {
		case "fmt ":
			if size < 16 || size > 1<<16 {
				return nil, errNotWAV
			}
			body := make([]byte, size)
			if _, err := io.ReadFull(r, body); err != nil {
				return nil, errNotWAV
			}
			format := binary.LittleEndian.Uint16(body[0:2])
			w.channels = int(binary.LittleEndian.Uint16(body[2:4]))
			w.rate = int(binary.LittleEndian.Uint32(body[4:8]))
			w.bits = int(binary.LittleEndian.Uint16(body[14:16]))
			if format == 0xFFFE && size >= 26 { // WAVE_FORMAT_EXTENSIBLE
				format = binary.LittleEndian.Uint16(body[24:26])
			}
			switch {
			case format == 1 && (w.bits == 8 || w.bits == 16 || w.bits == 24 || w.bits == 32):
			case format == 3 && (w.bits == 32 || w.bits == 64):
				w.float = true
			default:
				return nil, fmt.Errorf("WAV encoding %d with %d bits is not supported", format, w.bits)
			}
			if w.channels < 1 || w.rate < 1000 || w.rate > 768000 {
				return nil, errNotWAV
			}
			if size%2 == 1 {
				io.CopyN(io.Discard, r, 1)
			}
			gotFormat = true
		case "data":
			if !gotFormat {
				return nil, errNotWAV
			}
			w.frameBytes = w.channels * w.bits / 8
			// A size of 0 or 0xFFFFFFFF means "until the end" (streamed WAV).
			if size > 0 && size != 0xFFFFFFFF {
				w.r = io.LimitReader(r, size)
			} else {
				w.r = r
			}
			return w, nil
		default:
			if _, err := io.CopyN(io.Discard, r, size+size%2); err != nil {
				return nil, errNotWAV
			}
		}
	}
}

func (w *wavSource) SampleRate() int { return w.rate }

func (w *wavSource) Close() error {
	if w.f != nil {
		return w.f.Close()
	}
	return nil
}

func (w *wavSource) sample(b []byte) float32 {
	switch {
	case w.float && w.bits == 32:
		return math.Float32frombits(binary.LittleEndian.Uint32(b))
	case w.float:
		return float32(math.Float64frombits(binary.LittleEndian.Uint64(b)))
	case w.bits == 8:
		return (float32(b[0]) - 128) / 128
	case w.bits == 16:
		return float32(int16(binary.LittleEndian.Uint16(b))) / 32768
	case w.bits == 24:
		v := int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24) >> 8
		return float32(v) / 8388608
	default:
		return float32(int32(binary.LittleEndian.Uint32(b))) / 2147483648
	}
}

func (w *wavSource) ReadFrames(dst [][2]float32) (int, error) {
	need := len(dst) * w.frameBytes
	if cap(w.raw) < need {
		w.raw = make([]byte, need)
	}
	raw := w.raw[:need]
	got, err := io.ReadFull(w.r, raw)
	frames := got / w.frameBytes
	step := w.bits / 8
	for i := 0; i < frames; i++ {
		frame := raw[i*w.frameBytes:]
		left := w.sample(frame)
		right := left // mono plays the same on both sides
		if w.channels > 1 {
			right = w.sample(frame[step:])
		}
		dst[i] = [2]float32{left, right}
	}
	if err == io.ErrUnexpectedEOF {
		err = io.EOF
	}
	if frames > 0 && err == io.EOF {
		return frames, nil
	}
	return frames, err
}

// ---- FLAC ----

type flacSource struct {
	stream  *flac.Stream
	pending [][2]float32
	scale   float32
}

func openFLAC(filename string) (frameSource, error) {
	stream, err := flac.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(filename), err)
	}
	bits := stream.Info.BitsPerSample
	if bits == 0 || bits > 32 {
		stream.Close()
		return nil, fmt.Errorf("%s: unsupported FLAC sample size", filepath.Base(filename))
	}
	return &flacSource{stream: stream, scale: float32(math.Ldexp(1, int(bits)-1))}, nil
}

func (s *flacSource) SampleRate() int { return int(s.stream.Info.SampleRate) }
func (s *flacSource) Close() error    { return s.stream.Close() }

func (s *flacSource) ReadFrames(dst [][2]float32) (int, error) {
	for len(s.pending) == 0 {
		frame, err := s.stream.ParseNext()
		if err != nil {
			return 0, err
		}
		if len(frame.Subframes) == 0 {
			continue
		}
		left := frame.Subframes[0].Samples
		right := left
		if len(frame.Subframes) > 1 {
			right = frame.Subframes[1].Samples
		}
		out := make([][2]float32, len(left))
		for i := range left {
			out[i] = [2]float32{float32(left[i]) / s.scale, float32(right[i]) / s.scale}
		}
		s.pending = out
	}
	n := copy(dst, s.pending)
	s.pending = s.pending[n:]
	return n, nil
}

// ---- Ogg Vorbis ----

type vorbisSource struct {
	f        *os.File
	r        *oggvorbis.Reader
	channels int
	buf      []float32
}

func openVorbis(filename string) (frameSource, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	r, err := oggvorbis.NewReader(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w (Ogg Opus files need ffmpeg)", filepath.Base(filename), err)
	}
	return &vorbisSource{f: f, r: r, channels: r.Channels()}, nil
}

func (s *vorbisSource) SampleRate() int { return s.r.SampleRate() }
func (s *vorbisSource) Close() error    { return s.f.Close() }

func (s *vorbisSource) ReadFrames(dst [][2]float32) (int, error) {
	need := len(dst) * s.channels
	if cap(s.buf) < need {
		s.buf = make([]float32, need)
	}
	n, err := s.r.Read(s.buf[:need])
	frames := n / s.channels
	for i := 0; i < frames; i++ {
		left := s.buf[i*s.channels]
		right := left
		if s.channels > 1 {
			right = s.buf[i*s.channels+1]
		}
		dst[i] = [2]float32{left, right}
	}
	if frames > 0 && err == io.EOF {
		return frames, nil
	}
	return frames, err
}
