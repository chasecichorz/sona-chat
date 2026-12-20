package sounds

import (
	"runtime"
	"sync"
	"time"

	"git.stormux.org/storm/barnard/gumble/go-openal/openal"
)

// Player plays event sounds on a sound device of its own. Its OpenAL
// context is current only on its own thread (ALC_EXT_thread_local_context),
// so it never disturbs the voice stream, which owns the process-wide
// context. The device is opened when the first sound comes and closed after
// a quiet minute.
type Player struct {
	mu      sync.Mutex
	device  string
	volume  float64
	enabled bool
	queue   chan []byte
	once    sync.Once
	closed  chan struct{}
}

func NewPlayer() *Player {
	return &Player{queue: make(chan []byte, 8), closed: make(chan struct{}), enabled: true, volume: 0.5}
}

// Configure sets the output device ("" is the default), the volume (0 to 1)
// and whether sounds play at all.
func (p *Player) Configure(device string, volume float64, enabled bool) {
	p.mu.Lock()
	changed := device != p.device
	p.device, p.volume, p.enabled = device, volume, enabled
	p.mu.Unlock()
	if changed {
		// An empty sound tells the thread to reopen on the new device.
		select {
		case p.queue <- []byte{}:
		default:
		}
	}
}

// Play plays the sound of one of Barnard's events, if it has one. It never
// blocks: when sounds pile up, the newest is dropped.
func (p *Player) Play(event, what string) {
	p.mu.Lock()
	enabled, volume := p.enabled, p.volume
	p.mu.Unlock()
	if !enabled {
		return
	}
	t := Tone(event, what)
	if t == nil {
		return
	}
	p.once.Do(func() { go p.run() })
	select {
	case p.queue <- PCM(t, volume):
	default:
	}
}

// Close stops the thread and closes the device.
func (p *Player) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-p.closed:
	default:
		close(p.closed)
	}
}

type openDevice struct {
	device  *openal.Device
	context *openal.Context
	sources []openal.Source
	buffers map[openal.Source]openal.Buffer
}

func (p *Player) open() *openDevice {
	p.mu.Lock()
	name := p.device
	p.mu.Unlock()
	dev := openal.OpenDevice(name)
	if dev == nil && name != "" {
		dev = openal.OpenDevice("")
	}
	if dev == nil {
		return nil
	}
	ctx := dev.CreateContext()
	if ctx == nil {
		dev.CloseDevice()
		return nil
	}
	if !ctx.ActivateThread() {
		// Without thread-local contexts a second device would take the
		// voice stream's context away, so there are no event sounds.
		ctx.Destroy()
		dev.CloseDevice()
		return nil
	}
	return &openDevice{device: dev, context: ctx, buffers: map[openal.Source]openal.Buffer{}}
}

func (d *openDevice) reap(all bool) {
	kept := d.sources[:0]
	for _, s := range d.sources {
		if all || s.State() != openal.Playing {
			s.Stop()
			s.Delete()
			if b, ok := d.buffers[s]; ok {
				b.Delete()
				delete(d.buffers, s)
			}
			continue
		}
		kept = append(kept, s)
	}
	d.sources = kept
}

func (d *openDevice) close() {
	d.reap(true)
	openal.ClearThreadContext()
	d.context.Destroy()
	d.device.CloseDevice()
}

func (p *Player) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var dev *openDevice
	idle := time.NewTimer(time.Minute)
	defer func() {
		if dev != nil {
			dev.close()
		}
	}()
	for {
		select {
		case <-p.closed:
			return
		case <-idle.C:
			if dev != nil {
				dev.reap(false)
				if len(dev.sources) == 0 {
					dev.close()
					dev = nil
				}
			}
			idle.Reset(time.Minute)
		case pcm := <-p.queue:
			if len(pcm) == 0 {
				if dev != nil {
					dev.close()
					dev = nil
				}
				continue
			}
			if dev == nil {
				if dev = p.open(); dev == nil {
					continue
				}
			}
			dev.reap(false)
			source := openal.NewSource()
			buffer := openal.NewBuffer()
			buffer.SetData(openal.FormatStereo16, pcm, sampleRate)
			source.QueueBuffer(buffer)
			source.Play()
			dev.sources = append(dev.sources, source)
			dev.buffers[source] = buffer
			idle.Reset(time.Minute)
		}
	}
}
