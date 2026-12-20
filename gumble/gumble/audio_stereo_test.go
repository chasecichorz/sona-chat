package gumble

import (
	"testing"
	"time"
)

type testAudioEncoder struct{ channels int }

func (*testAudioEncoder) ID() int                                  { return 4 }
func (*testAudioEncoder) Encode([]int16, int, int) ([]byte, error) { return nil, nil }
func (*testAudioEncoder) Reset()                                   {}

func TestEncoderForAudioBufferPreservesStereoMicrophone(t *testing.T) {
	for _, interval := range []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond} {
		config := NewConfig()
		config.AudioInterval = interval
		mono, stereo := &testAudioEncoder{channels: 1}, &testAudioEncoder{channels: 2}
		client := &Client{Config: config, AudioEncoder: mono, AudioEncoderStereo: stereo}
		frameSize := config.AudioFrameSize()

		if got := client.encoderForAudioBuffer(make(AudioBuffer, frameSize*AudioChannels)); got != stereo {
			t.Errorf("%v: stereo microphone selected mono encoder", interval)
		}
		client.useStereoEncoder = true
		if got := client.encoderForAudioBuffer(make(AudioBuffer, frameSize)); got != mono {
			t.Errorf("%v: mono microphone selected stereo encoder during file playback", interval)
		}
		client.useStereoEncoder = false
		if got := client.encoderForAudioBuffer(make(AudioBuffer, frameSize)); got != mono {
			t.Errorf("%v: mono microphone selected stereo encoder", interval)
		}
	}
}
