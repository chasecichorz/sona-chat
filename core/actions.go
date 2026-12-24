package core

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"git.stormux.org/storm/barnard/fileplayback"
	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/gumble/gumbleopenal"
	"git.stormux.org/storm/barnard/recording"
	"git.stormux.org/storm/barnard/settings"
)

// ToggleTalking turns the microphone on or off (Barnard's talk key).
func (c *Core) ToggleTalking() {
	c.SetTalking(!c.Transmitting())
}

// SetTalking turns the microphone on or off. Like Barnard, it refuses while
// disconnected, in a channel muted for you, or while you are muted.
func (c *Core) SetTalking(on bool) {
	if on == c.Transmitting() {
		return
	}
	if !on {
		c.stopTransmission()
		return
	}
	client := c.Client()
	switch {
	case client == nil || !c.Connected():
		c.line("You cannot talk while not connected", true)
		return
	case client.Self != nil && client.Self.Channel != nil && c.isChannelMuted(client.Self.Channel.ID):
		c.line("You cannot talk in a channel you muted", true)
		return
	case c.selfMuted():
		c.line("You cannot talk while you are muted", true)
		return
	}
	c.endMicTestForTalking()
	c.applyQualityBeforeSending()
	input := c.S.Snapshot().InputDevice
	var startErr error
	started := c.withStream(func(stream *gumbleopenal.Stream) {
		if !stream.HasMicrophone() {
			startErr = errors.New("no microphone was found")
			return
		}
		startErr = stream.StartSource(&input)
	})
	if !started {
		startErr = errors.New("sound is not ready yet")
	}
	if startErr != nil {
		c.line("Could not start talking: "+startErr.Error(), true)
		return
	}
	c.setTransmitting(true, true)
	c.event("micup", "me", "")
	c.line("Talking", true)
}

func (c *Core) stopTransmission() {
	if !c.Transmitting() {
		return
	}
	c.withStream(func(stream *gumbleopenal.Stream) { _ = stream.StopSource() })
	c.setTransmitting(false, true)
	c.event("micdown", "me", "")
	c.line("Stopped talking", true)
}

func (c *Core) selfMuted() bool {
	client := c.Client()
	if client == nil || client.Self == nil {
		return false
	}
	muted := false
	client.Do(func() { muted = client.Self.SelfMuted })
	return muted
}

func (c *Core) selfDeafened() bool {
	client := c.Client()
	if client == nil || client.Self == nil {
		return false
	}
	deaf := false
	client.Do(func() { deaf = client.Self.SelfDeafened })
	return deaf
}

// SelfMuted and SelfDeafened report your own state on the server.
func (c *Core) SelfMuted() bool    { return c.selfMuted() }
func (c *Core) SelfDeafened() bool { return c.selfDeafened() }

// ToggleSelfMute mutes or unmutes you for everyone (Barnard's Alt+M).
func (c *Core) ToggleSelfMute() {
	client := c.Client()
	if client == nil || client.Self == nil || !c.Connected() {
		c.line("You cannot mute yourself while not connected", true)
		return
	}
	muted := !c.selfMuted()
	if !muted && c.selfDeafened() {
		c.stateMu.Lock()
		c.unmuteOnUndeafen = false
		c.stateMu.Unlock()
		client.Self.SetSelfMutedAndDeafened(false, false)
		c.event("unmuteundeafen", "me", "")
		c.line("You unmuted and undeafened yourself", true)
		return
	}
	if muted && c.Transmitting() {
		c.stopTransmission()
	}
	client.Self.SetSelfMuted(muted)
	if muted {
		c.event("mute", "me", "")
		c.line("You muted yourself", true)
	} else {
		c.event("unmute", "me", "")
		c.line("You unmuted yourself", true)
	}
	c.changed()
}

// ToggleSelfDeafen deafens or undeafens you (Barnard's Alt+D).
func (c *Core) ToggleSelfDeafen() {
	client := c.Client()
	if client == nil || client.Self == nil || !c.Connected() {
		c.line("You cannot deafen yourself while not connected", true)
		return
	}
	deafen := !c.selfDeafened()
	c.stateMu.Lock()
	unmuteLater := c.unmuteOnUndeafen
	c.stateMu.Unlock()
	if deafen {
		was := c.Transmitting()
		c.stateMu.Lock()
		c.transmitOnUndeafen = was
		c.stateMu.Unlock()
		if was {
			c.stopTransmission()
		}
	}
	var muted bool
	if deafen {
		muted, unmuteLater = true, !c.selfMuted()
	} else {
		muted, unmuteLater = !unmuteLater, false
	}
	c.stateMu.Lock()
	c.unmuteOnUndeafen = unmuteLater
	c.stateMu.Unlock()
	client.Self.SetSelfMutedAndDeafened(muted, deafen)
	switch {
	case deafen:
		c.event("mutedeafen", "me", "")
		c.line("You muted and deafened yourself", true)
	case muted:
		c.event("muteundeafen", "me", "")
		c.line("You undeafened yourself. Your microphone stays muted", true)
	default:
		c.event("unmuteundeafen", "me", "")
		c.line("You unmuted and undeafened yourself", true)
	}
	c.changed()
}

func (c *Core) userBySession(session uint32) *gumble.User {
	client := c.Client()
	if client == nil {
		return nil
	}
	var u *gumble.User
	client.Do(func() { u = client.Users[session] })
	return u
}

func (c *Core) channelByID(id uint32) *gumble.Channel {
	client := c.Client()
	if client == nil {
		return nil
	}
	var ch *gumble.Channel
	client.Do(func() { ch = client.Channels[id] })
	return ch
}

func (c *Core) usersIn(ch *gumble.Channel) []*gumble.User {
	client := c.Client()
	var users []*gumble.User
	if client == nil || ch == nil {
		return nil
	}
	client.Do(func() {
		for _, u := range ch.Users {
			users = append(users, u)
		}
	})
	return users
}

func (c *Core) applyRememberedAudio(u *gumble.User) {
	client := u.GetClient()
	if client == nil {
		return
	}
	a := c.S.GetUserAudio(client.Config.Address, u.Name)
	u.SetBoost(a.Boost)
	u.SetVolume(a.Volume)
	u.SetLocallyMuted(a.LocallyMuted)
	c.withStream(func(s *gumbleopenal.Stream) { s.UpdateUserGain(u) })
}

func (c *Core) saveUserAudio(u *gumble.User) {
	client := u.GetClient()
	if client == nil {
		return
	}
	err := c.S.SetUserAudio(client.Config.Address, u.Name, settings.UserAudio{
		Boost: u.Boost(), Volume: u.Volume(), LocallyMuted: u.LocallyMuted(),
	})
	if err != nil {
		c.line("Could not save the volume: "+err.Error(), false)
	}
}

func (c *Core) setLocalMute(u *gumble.User, muted bool) {
	u.SetLocallyMuted(muted)
	c.withStream(func(s *gumbleopenal.Stream) { s.UpdateUserGain(u) })
	c.saveUserAudio(u)
}

// ToggleMuteUser mutes or unmutes a person for you only (Barnard's M). On
// yourself it mutes you for everyone, as in Barnard.
func (c *Core) ToggleMuteUser(session uint32) {
	u := c.userBySession(session)
	if u == nil {
		return
	}
	client := c.Client()
	if client != nil && client.Self != nil && client.Self.Session == session {
		c.ToggleSelfMute()
		return
	}
	muted := !u.LocallyMuted()
	c.setLocalMute(u, muted)
	if muted {
		c.line(u.Name+" is muted for you", true)
	} else {
		c.line(u.Name+" is unmuted for you", true)
	}
	c.changed()
}

// ToggleMuteChannel mutes or unmutes everyone in a channel for you.
func (c *Core) ToggleMuteChannel(id uint32) {
	ch := c.channelByID(id)
	if ch == nil {
		return
	}
	muted := !c.isChannelMuted(id)
	for _, u := range c.usersIn(ch) {
		if u.LocallyMuted() != muted {
			c.setLocalMute(u, muted)
		}
	}
	c.stateMu.Lock()
	if muted {
		c.mutedChannels[id] = true
	} else {
		delete(c.mutedChannels, id)
	}
	c.stateMu.Unlock()
	if muted {
		c.line(ch.Name+" is muted for you", true)
		client := c.Client()
		if client != nil && client.Self != nil && client.Self.Channel != nil && client.Self.Channel.ID == id {
			c.stopTransmission()
		}
	} else {
		c.line(ch.Name+" is unmuted for you", true)
	}
	c.changed()
}

// VolumePercent is how loud a person is for you: 100 is normal, more is
// boosted, as Barnard shows it.
func VolumePercent(u *gumble.User) int {
	return int(u.Volume()*100 + float32(u.Boost()-1)*10 + 0.5)
}

// ChangeVolume makes people louder or quieter for you by change (0.1 is 10
// percent), Barnard's left and right arrows. It returns the new level of the
// first person.
func (c *Core) ChangeVolume(sessions []uint32, change float32) int {
	level := -1
	for _, session := range sessions {
		u := c.userBySession(session)
		if u == nil {
			continue
		}
		boost := uint16(1)
		ng := u.Volume() + float32(u.Boost()-1)/10 + change
		if ng > 1.0 {
			boost = uint16(ng*10) - 10 + 1
			ng = 1.0
		}
		if ng < 0 {
			ng = 0
		}
		u.SetBoost(boost)
		u.SetVolume(ng)
		c.withStream(func(s *gumbleopenal.Stream) { s.UpdateUserGain(u) })
		c.saveUserAudio(u)
		if level < 0 {
			level = VolumePercent(u)
		}
	}
	c.changed()
	return level
}

// ResetVolume puts people back to normal volume and unmutes them for you.
func (c *Core) ResetVolume(sessions []uint32) {
	for _, session := range sessions {
		u := c.userBySession(session)
		if u == nil {
			continue
		}
		u.SetBoost(1)
		u.SetVolume(1)
		u.SetLocallyMuted(false)
		c.withStream(func(s *gumbleopenal.Stream) { s.UpdateUserGain(u) })
		c.saveUserAudio(u)
	}
	c.changed()
}

// ChannelSessions lists the people in a channel, for channel-wide volume.
func (c *Core) ChannelSessions(id uint32) []uint32 {
	var out []uint32
	for _, u := range c.usersIn(c.channelByID(id)) {
		out = append(out, u.Session)
	}
	return out
}

// Join moves you to a channel.
func (c *Core) Join(id uint32) {
	client := c.Client()
	ch := c.channelByID(id)
	if client == nil || client.Self == nil || ch == nil {
		return
	}
	if client.Self.Channel != nil && client.Self.Channel.ID == id {
		c.line("You are already in "+ch.Name, true)
		return
	}
	client.Self.Move(ch)
}

// JoinByName moves you to the first channel with that name.
func (c *Core) JoinByName(name string) bool {
	client := c.Client()
	if client == nil {
		return false
	}
	var found uint32
	ok := false
	client.Do(func() {
		// A path from the top first, such as "Games/Poker" (Barnard's
		// join.go), then a name anywhere on the server.
		parts := []string{}
		for _, p := range strings.Split(name, "/") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			return
		}
		if root := client.Channels[0]; root != nil {
			if ch := root.Find(parts...); ch != nil {
				found, ok = ch.ID, true
				return
			}
		}
		if len(parts) > 1 {
			return
		}
		for id, ch := range client.Channels {
			if strings.EqualFold(ch.Name, parts[0]) {
				found, ok = id, true
				return
			}
		}
	})
	if ok {
		c.Join(found)
	}
	return ok
}

// ChannelMutedForMe reports whether you muted a whole channel for yourself.
func (c *Core) ChannelMutedForMe(id uint32) bool { return c.isChannelMuted(id) }

// SendChat sends a message to your channel.
func (c *Core) SendChat(text string) bool {
	text = strings.TrimSpace(text)
	client := c.Client()
	if text == "" {
		return false
	}
	if client == nil || client.Self == nil || client.Self.Channel == nil || !c.Connected() {
		c.line("You cannot send messages while not connected", true)
		return false
	}
	client.Self.Channel.Send(text, false)
	c.line(fmt.Sprintf("%s: %s", client.Self.Name, Esc(text)), false)
	return true
}

// SendPrivate sends a private message to one person.
func (c *Core) SendPrivate(session uint32, text string) bool {
	text = strings.TrimSpace(text)
	u := c.userBySession(session)
	if text == "" || u == nil {
		return false
	}
	u.Send(text)
	c.line(fmt.Sprintf("Private message to %s: %s", u.Name, Esc(text)), false)
	return true
}

// FilePlaying reports whether a file is being sent.
func (c *Core) FilePlaying() bool {
	c.fileMu.Lock()
	defer c.fileMu.Unlock()
	return c.file != nil && c.file.IsPlaying()
}

// FFmpegAvailable reports whether ffmpeg can be found, for files and
// recording formats Barnard cannot handle itself.
func FFmpegAvailable() bool {
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		return true
	}
	if exe, err := os.Executable(); err == nil {
		for _, name := range []string{"ffmpeg.exe", "ffmpeg"} {
			if _, err := os.Stat(filepath.Join(filepath.Dir(exe), name)); err == nil {
				return true
			}
		}
	}
	return false
}

// PlayFile sends a sound file (or, with ffmpeg, a web address) to the
// channel in stereo, and plays it to you too (Barnard's /file).
func (c *Core) PlayFile(name string) {
	name = strings.TrimSpace(name)
	isURL := strings.Contains(name, "://")
	if name == "" {
		return
	}
	if !isURL {
		if _, err := os.Stat(name); err != nil {
			c.line("File not found: "+name, true)
			return
		}
	}
	if !fileplayback.NativeFormat(name) && !FFmpegAvailable() {
		c.line("Sona Chat can play WAV, FLAC and Ogg Vorbis files. For other files and web addresses, put ffmpeg.exe next to SonaChat.exe", true)
		return
	}
	client := c.Client()
	if client == nil || !c.Connected() {
		c.line("You cannot play a file while not connected", true)
		return
	}
	c.fileMu.Lock()
	defer c.fileMu.Unlock()
	if c.file == nil {
		c.line("Sound is not ready yet", true)
		return
	}
	if c.file.IsPlaying() {
		c.line("A file is already playing. Stop it first", true)
		return
	}
	// The file is sent: Test my microphone ends, as when you talk.
	c.endMicTestForTalking()
	// The file is read in packets of the length in use: a packet length
	// that waited is taken now, while nothing is sent.
	c.applyQualityBeforeSending()
	if err := c.file.PlayFile(name); err != nil {
		c.line("Could not play the file: "+err.Error(), true)
		return
	}
	client.EnableStereoEncoder()
	if !c.Transmitting() {
		input := c.S.Snapshot().InputDevice
		var startErr error
		started := c.withStream(func(stream *gumbleopenal.Stream) { startErr = stream.StartSource(&input) })
		if !started {
			startErr = errors.New("sound is not ready yet")
		}
		if startErr != nil {
			c.line("Could not start sending: "+startErr.Error(), true)
			_ = c.file.Stop()
			client.DisableStereoEncoder()
			return
		}
		// Sending a file is not the talk switch: it is not remembered.
		c.setTransmitting(true, false)
	}
	how := "in stereo"
	if c.S.Snapshot().SendMono {
		how = "in mono, as Stereo or mono when sending says"
	}
	c.line("Playing "+filepath.Base(name)+" "+how, true)
	c.changed()
}

// StopFile stops the file. Talking stays on, as in Barnard.
func (c *Core) StopFile() {
	c.fileMu.Lock()
	defer c.fileMu.Unlock()
	if c.file == nil || !c.file.IsPlaying() {
		c.line("No file is playing", true)
		return
	}
	if err := c.file.Stop(); err != nil {
		c.line("Could not stop the file: "+err.Error(), true)
		return
	}
	if client := c.Client(); client != nil {
		client.DisableStereoEncoder()
	}
	c.line("The file is stopped", true)
	c.changed()
}

// SetMicVolume sets the microphone level, 0 to 1.
func (c *Core) SetMicVolume(v float32) float32 {
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	_ = c.S.Update(func(s *settings.Settings) { s.MicVolume = v })
	c.withStream(func(s *gumbleopenal.Stream) { s.SetMicVolume(v, false) })
	c.withMicTest(func(s *gumbleopenal.Stream) { s.SetMicVolume(v, false) })
	return v
}

// ToggleNoiseSuppression turns RNNoise on the microphone on or off (F9).
func (c *Core) ToggleNoiseSuppression() bool {
	on := !c.noise.IsEnabled()
	c.noise.SetEnabled(on)
	_ = c.S.Update(func(s *settings.Settings) { s.NoiseSuppressionEnabled = on })
	if on {
		c.line("Noise suppression on", true)
	} else {
		c.line("Noise suppression off", true)
	}
	return on
}

// ToggleAGC turns automatic microphone level on or off (F12).
func (c *Core) ToggleAGC() bool {
	on := !c.S.Snapshot().AGCEnabled
	_ = c.S.Update(func(s *settings.Settings) { s.AGCEnabled = on })
	c.withStream(func(s *gumbleopenal.Stream) { s.SetAGCEnabled(on) })
	c.withMicTest(func(s *gumbleopenal.Stream) { s.SetAGCEnabled(on) })
	if on {
		c.line("Automatic microphone level on", true)
	} else {
		c.line("Automatic microphone level off", true)
	}
	return on
}

// ApplySettings uses changed sound settings. New sound devices need a new
// connection; the window makes one.
func (c *Core) ApplySettings() {
	snap := c.S.Snapshot()
	c.noise.SetEnabled(snap.NoiseSuppressionEnabled)
	c.Sounds.Configure(snap.OutputDevice, float64(snap.SoundVolume), snap.EventSounds)
	apply := func(s *gumbleopenal.Stream) {
		s.SetAGCEnabled(snap.AGCEnabled)
		s.SetMicVolume(snap.MicVolume, false)
		s.SetMonitorGain(clampVolume(snap.MonitorVolume))
	}
	c.withStream(func(s *gumbleopenal.Stream) {
		apply(s)
		s.SetMonitor(snap.MonitorAudio)
	})
	c.withMicTest(apply)
}

// Status is a short sentence about where you are and what is on.
func (c *Core) Status() string {
	client := c.Client()
	if client == nil || !c.Connected() {
		text := "Not connected"
		if c.Connecting() {
			text = "Connecting to " + c.Server().Name
		}
		if c.MicTesting() {
			text += ", testing your microphone"
		}
		return text
	}
	parts := []string{}
	if client.Self != nil && client.Self.Channel != nil {
		parts = append(parts, fmt.Sprintf("Connected to %s, in %s", c.Server().Name, client.Self.Channel.Name))
	}
	if c.Transmitting() {
		parts = append(parts, "talking")
	} else {
		parts = append(parts, "not talking")
	}
	if c.selfDeafened() {
		parts = append(parts, "deafened")
	} else if c.selfMuted() {
		parts = append(parts, "muted")
	}
	if c.FilePlaying() {
		parts = append(parts, "playing a file")
	}
	if c.Recording() {
		parts = append(parts, "recording")
	}
	if c.MicTesting() {
		parts = append(parts, "testing your microphone")
	}
	if c.Monitoring() {
		parts = append(parts, "monitor on")
	}
	if !c.HasMicrophone() {
		parts = append(parts, "no microphone")
	} else if c.StereoMicrophone() {
		parts = append(parts, "stereo microphone")
	}
	return strings.Join(parts, ", ")
}

// FullStatus is Status with the audio quality, as the status key says it.
func (c *Core) FullStatus() string {
	return c.Status() + ". " + c.Quality().Text()
}

// SayStatus plays Barnard's status tones and says the status.
func (c *Core) SayStatus() {
	what := "not transmitting"
	if c.Transmitting() {
		what = "transmitting"
	}
	c.event("status", "me", what)
	c.line(c.FullStatus(), true)
}

// ---- recording (Barnard's recording_control.go) ----

// Recording reports whether a recording is running or starting.
func (c *Core) Recording() bool {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	return c.recorder != nil || c.recordingStarting
}

// ToggleRecording starts or stops recording what you hear and say.
func (c *Core) ToggleRecording() {
	if c.Recording() {
		c.stopRecording(true)
	} else {
		c.startRecording()
	}
}

func (c *Core) startRecording() {
	client := c.Client()
	if client == nil || client.Self == nil || !c.Connected() {
		c.line("You can record only while connected", true)
		return
	}
	c.recMu.Lock()
	if c.recordingAllowed != nil && !*c.recordingAllowed {
		c.recMu.Unlock()
		c.line("This server does not allow recording", true)
		return
	}
	if c.recorder != nil || c.recordingStarting {
		c.recMu.Unlock()
		return
	}
	c.recordingStarting = true
	c.recMu.Unlock()
	// The server tells everyone that you record; the recorder starts when
	// the server confirms, as in Barnard.
	client.Self.SetRecording(true)
	c.line("Starting to record", false)
	c.changed()
}

func (c *Core) recordingFormat() string {
	format := recording.NormalizeFormat(c.S.Snapshot().RecordingFormat)
	if format != recording.FormatWAV && !FFmpegAvailable() {
		return recording.FormatWAV
	}
	return format
}

func (c *Core) finishRecordingStart() {
	c.recMu.Lock()
	if !c.recordingStarting || c.recorder != nil {
		c.recMu.Unlock()
		return
	}
	c.recMu.Unlock()
	client := c.Client()
	if client == nil {
		return
	}
	dir := c.S.Snapshot().RecordingDirectory
	rec, err := recording.New(dir, c.recordingFormat(), time.Now(),
		client.Config.AudioFrameSize(), client.Config.AudioInterval)
	if err != nil {
		c.recMu.Lock()
		c.recordingStarting = false
		c.recMu.Unlock()
		c.line("Could not start recording: "+err.Error(), true)
		client.Self.SetRecording(false)
		c.changed()
		return
	}
	c.recMu.Lock()
	if !c.recordingStarting {
		c.recMu.Unlock()
		_ = rec.Stop()
		return
	}
	c.recorder = rec
	c.recordingStarting = false
	c.withStream(func(s *gumbleopenal.Stream) { s.SetRecorder(rec) })
	c.recMu.Unlock()
	c.event("recordstart", "me", rec.Path())
	c.line("Recording to "+rec.Path(), true)
	c.changed()
}

func (c *Core) detachRecorder() (*recording.Recorder, bool) {
	c.recMu.Lock()
	defer c.recMu.Unlock()
	rec := c.recorder
	pending := c.recordingStarting
	c.recorder = nil
	c.recordingStarting = false
	c.withStream(func(s *gumbleopenal.Stream) { s.SetRecorder(nil) })
	return rec, pending
}

func (c *Core) stopRecording(tellServer bool) {
	rec, pending := c.detachRecorder()
	client := c.Client()
	if tellServer && client != nil && client.Self != nil && (rec != nil || pending) {
		client.Self.SetRecording(false)
	}
	if rec == nil {
		if pending {
			c.line("Recording cancelled", true)
		}
		c.changed()
		return
	}
	if err := rec.Stop(); err != nil {
		c.line("The recording stopped with an error: "+err.Error(), true)
	} else {
		c.event("recordstop", "me", rec.Path())
		c.line("Recording saved: "+rec.Path(), true)
	}
	c.changed()
}

func (c *Core) stopRecordingForDisconnect() {
	rec, _ := c.detachRecorder()
	if rec != nil {
		if err := rec.Stop(); err != nil {
			c.line("The recording stopped with an error: "+err.Error(), true)
		} else {
			c.line("Recording saved: "+rec.Path(), true)
		}
	}
}

func (c *Core) handleRecordingChange(e *gumble.UserChangeEvent) {
	u := e.User
	if u == e.Client.Self {
		if u.Recording {
			c.finishRecordingStart()
		} else {
			c.recMu.Lock()
			had := c.recorder != nil
			c.recMu.Unlock()
			if had {
				c.stopRecording(false)
			}
		}
		return
	}
	if u.Recording {
		c.line(u.Name+" started recording", true)
		c.event("userrecordstart", u.Name, "")
	} else {
		c.line(u.Name+" stopped recording", true)
		c.event("userrecordstop", u.Name, "")
	}
}

func (c *Core) handleRecordingAllowed(allowed *bool) {
	if allowed == nil {
		return
	}
	value := *allowed
	c.recMu.Lock()
	c.recordingAllowed = &value
	active := c.recorder != nil || c.recordingStarting
	c.recMu.Unlock()
	if !value && active {
		c.line("This server does not allow recording", true)
		c.stopRecording(true)
	}
}
