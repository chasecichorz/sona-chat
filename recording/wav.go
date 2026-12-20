package recording

import (
	"encoding/binary"
	"os"

	"git.stormux.org/storm/barnard/gumble/gumble"
)

// wavWriter writes 48 kHz 16-bit stereo PCM to a WAV file. The sizes in the
// header are filled in when the recording stops.
type wavWriter struct {
	f     *os.File
	bytes uint32
}

func newWAVWriter(f *os.File) (*wavWriter, error) {
	w := &wavWriter{f: f}
	if _, err := f.Write(wavHeader(0)); err != nil {
		return nil, err
	}
	return w, nil
}

func wavHeader(dataBytes uint32) []byte {
	const channels = gumble.AudioChannels
	const bits = 16
	rate := uint32(gumble.AudioSampleRate)
	h := make([]byte, 44)
	copy(h[0:], "RIFF")
	binary.LittleEndian.PutUint32(h[4:], 36+dataBytes)
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], channels)
	binary.LittleEndian.PutUint32(h[24:], rate)
	binary.LittleEndian.PutUint32(h[28:], rate*channels*bits/8)
	binary.LittleEndian.PutUint16(h[32:], channels*bits/8)
	binary.LittleEndian.PutUint16(h[34:], bits)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], dataBytes)
	return h
}

func (w *wavWriter) Write(p []byte) (int, error) {
	n, err := w.f.Write(p)
	w.bytes += uint32(n)
	return n, err
}

// Close writes the final sizes into the header and closes the file.
func (w *wavWriter) Close() error {
	if w.f == nil {
		return os.ErrClosed
	}
	f := w.f
	w.f = nil
	if _, err := f.WriteAt(wavHeader(w.bytes), 0); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
