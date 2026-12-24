// Package core is Barnard's Mumble client without a user interface: the
// connection (gumble), sound (gumbleopenal and OpenAL Soft), stereo Opus,
// file playback, recording and event sounds. The Windows window drives it,
// and so does the small test client in cmd/barnard-headless. Most of it is
// Barnard's own logic from client.go, ui.go and recording_control.go,
// moved here so a window can use it instead of the terminal.
package core

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/kennygrant/sanitize"

	"git.stormux.org/storm/barnard/fileplayback"
	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/gumble/gumbleopenal"
	"git.stormux.org/storm/barnard/gumble/opus"
	"git.stormux.org/storm/barnard/noise"
	"git.stormux.org/storm/barnard/recording"
	"git.stormux.org/storm/barnard/settings"
	"git.stormux.org/storm/barnard/sounds"
)

// UI is what the core tells the window. Both may be called from any
// goroutine; the window must hand the work to its own thread.
type UI interface {
	// Line adds a line to the chat history. speak asks for it to be read
	// by the screen reader as well (events and messages from others).
	Line(text string, speak bool)
	// Changed means the channels, people or the talk state changed.
	Changed()
}

// UntrustedCertificateError is returned by a connection when the server's
// certificate is not one Windows trusts (Mumble servers often make their
// own). The window can ask the person and connect again with Fingerprint.
type UntrustedCertificateError struct {
	Server      settings.SavedServer
	Fingerprint string
	Reason      error
}

func (e *UntrustedCertificateError) Error() string {
	return fmt.Sprintf("the server's certificate is not trusted: %v", e.Reason)
}

// Options are settings for a run that do not go in the settings file.
type Options struct {
	AudioInterval time.Duration // 10 ms, as Barnard
	JitterBuffer  time.Duration // 40 ms, as Barnard
	Buffers       int           // 16, as Barnard
	DisableUDP    bool
	// Certificate is the person's own certificate (a PEM file with its
	// key), as Barnard's -certificate. nil makes one and keeps it next to
	// the settings, as the Windows window does; "" connects without one.
	Certificate *string
	// Insecure skips the check of the server's certificate (Barnard's
	// -insecure, a server the person chose to trust in the Linux window).
	Insecure bool
}

type Core struct {
	S    *settings.Settings
	ui   UI
	opts Options

	Sounds *sounds.Player
	noise  *noise.Suppressor

	// connMu guards everything about the current connection.
	connMu        sync.RWMutex
	client        *gumble.Client
	stream        *gumbleopenal.Stream
	server        settings.SavedServer
	connected     bool
	connecting    bool
	wantConnected bool
	reconnectStop chan struct{}
	generation    int

	fileMu        sync.Mutex
	file          *fileplayback.Player
	stereoEncoder gumble.AudioEncoder

	stateMu            sync.RWMutex
	tx                 bool
	unmuteOnUndeafen   bool
	transmitOnUndeafen bool
	mutedChannels      map[uint32]bool
	userChannels       map[uint32]uint32

	// Channel passwords and access list changes (admin.go).
	adminMu      sync.Mutex
	pendingACL   *pendingACL
	pendingToken *pendingToken

	// What the actions menu shows from the server's answers (menu.go).
	menuMu   sync.Mutex
	banList  gumble.BanList
	userList gumble.RegisteredUsers
	lastACL  *gumble.ACL

	// The audio quality (quality.go).
	q qualityState

	// Test my microphone (monitor.go).
	test micTestState

	recMu             sync.Mutex
	recorder          *recording.Recorder
	recordingStarting bool
	recordingAllowed  *bool

	notify chan []string
}

// New makes the core. Call Close when the program ends.
func New(s *settings.Settings, ui UI, opts Options) *Core {
	if opts.AudioInterval == 0 {
		opts.AudioInterval = 10 * time.Millisecond
	}
	if opts.JitterBuffer == 0 {
		opts.JitterBuffer = 40 * time.Millisecond
	}
	if opts.Buffers == 0 {
		opts.Buffers = 16
	}
	// Without a microphone people can still listen, and send files.
	gumbleopenal.AllowMissingMicrophone = true
	recording.FilePrefix = "sona-chat-recording"
	c := &Core{
		S:             s,
		ui:            ui,
		opts:          opts,
		Sounds:        sounds.NewPlayer(),
		noise:         noise.NewSuppressor(),
		mutedChannels: map[uint32]bool{},
		userChannels:  map[uint32]uint32{},
	}
	snap := s.Snapshot()
	c.noise.SetEnabled(snap.NoiseSuppressionEnabled)
	c.Sounds.Configure(snap.OutputDevice, float64(snap.SoundVolume), snap.EventSounds)
	c.notify = startNotifyRunner(snap.NotifyCommand)
	return c
}

// Close disconnects and releases the sound devices.
func (c *Core) Close() {
	c.stopMicTest()
	c.Disconnect()
	c.Sounds.Close()
}

// Esc makes server text safe and plain: control and direction characters
// are removed and HTML tags are taken out, as Barnard does.
func Esc(str string) string {
	clean := strings.Map(func(r rune) rune {
		if r == 0x7f || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, str)
	return strings.TrimSpace(sanitize.HTML(clean))
}

func (c *Core) line(text string, speak bool) {
	if c.ui != nil {
		c.ui.Line(text, speak)
	}
}

func (c *Core) changed() {
	if c.ui != nil {
		c.ui.Changed()
	}
}

// event plays the event's sound and runs the person's own notification
// command, if they set one.
func (c *Core) event(event, who, what string) {
	c.Sounds.Play(event, what)
	select {
	case c.notify <- []string{event, who, what}:
	default:
	}
}

// Client returns the current connection, or nil.
func (c *Core) Client() *gumble.Client {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	return c.client
}

// Connected reports whether there is a working connection.
func (c *Core) Connected() bool {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	return c.connected
}

// Connecting reports whether a connection is being made or remade.
func (c *Core) Connecting() bool {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	return c.connecting || (c.wantConnected && !c.connected)
}

// Server is the server of the current (or last) connection.
func (c *Core) Server() settings.SavedServer {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	return c.server
}

func (c *Core) withStream(action func(*gumbleopenal.Stream)) bool {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	if c.stream == nil {
		return false
	}
	action(c.stream)
	return true
}

// HasMicrophone is false when no microphone could be opened.
func (c *Core) HasMicrophone() bool {
	has := false
	c.withStream(func(s *gumbleopenal.Stream) { has = s.HasMicrophone() })
	return has
}

// StereoMicrophone is true when the microphone is captured in stereo.
func (c *Core) StereoMicrophone() bool {
	stereo := false
	c.withStream(func(s *gumbleopenal.Stream) { stereo = s.HasMicrophone() && s.SourceChannels() == 2 })
	return stereo
}

func (c *Core) tlsConfig(server settings.SavedServer, cert *tls.Certificate) (*tls.Config, *string) {
	host, _, err := net.SplitHostPort(server.Address())
	if err != nil {
		host = server.Host
	}
	seen := new(string)
	cfg := &tls.Config{
		ServerName: host,
		// The check is done below, so that a self-made certificate can be
		// recognised and offered to the person instead of just failing.
		InsecureSkipVerify: true,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("the server sent no certificate")
			}
			sum := sha256.Sum256(raw[0])
			*seen = hex.EncodeToString(sum[:])
			if server.Fingerprint != "" {
				if strings.EqualFold(server.Fingerprint, *seen) {
					return nil
				}
				return fmt.Errorf("the certificate changed since you trusted it")
			}
			certs := make([]*x509.Certificate, 0, len(raw))
			for _, r := range raw {
				parsed, err := x509.ParseCertificate(r)
				if err != nil {
					return err
				}
				certs = append(certs, parsed)
			}
			opts := x509.VerifyOptions{DNSName: host, Intermediates: x509.NewCertPool()}
			for _, inter := range certs[1:] {
				opts.Intermediates.AddCert(inter)
			}
			_, err := certs[0].Verify(opts)
			return err
		},
	}
	if cert != nil {
		cfg.Certificates = []tls.Certificate{*cert}
	}
	return cfg, seen
}

// Connect connects to a server in the background. done is called (from the
// connecting goroutine) with nil once connected, or with the error. A
// connection that drops later is made again every 15 seconds, as Barnard
// does, until Disconnect.
func (c *Core) Connect(server settings.SavedServer, done func(error)) {
	c.Disconnect()
	// A new server: its limit is not known until it says it.
	c.q.mu.Lock()
	c.q.serverMax = 0
	c.q.mu.Unlock()
	c.connMu.Lock()
	c.server = server
	c.wantConnected = true
	c.connecting = true
	c.generation++
	gen := c.generation
	stop := make(chan struct{})
	c.reconnectStop = stop
	c.connMu.Unlock()
	c.changed()
	go func() {
		err := c.dial(server, gen)
		c.connMu.Lock()
		c.connecting = false
		if err != nil && c.generation == gen {
			c.wantConnected = false
		}
		c.connMu.Unlock()
		c.changed()
		if done != nil {
			done(err)
		}
	}()
}

func (c *Core) dial(server settings.SavedServer, gen int) error {
	snap := c.S.Snapshot()
	username := strings.TrimSpace(server.Username)
	if username == "" {
		username = strings.TrimSpace(snap.Username)
	}
	if username == "" {
		username = settings.AccountName()
	}
	config := gumble.NewConfig()
	config.Username = username
	config.Password = server.Password
	config.Address = server.Address()
	config.AudioInterval = c.resolve(c.quality()).Interval
	config.IncomingAudioBuffer = c.opts.JitterBuffer
	config.Buffers = c.opts.Buffers
	config.DisableUDP = c.opts.DisableUDP
	// The bitrate follows the person's audio quality and the server's
	// limit (quality.go), from OnConnect on.
	config.Attach(&listener{c: c, gen: gen})
	// Channel passwords that worked before on this server (admin.go).
	config.Tokens = gumble.AccessTokens(c.S.GetTokens(server.Address()))

	var certPtr *tls.Certificate
	switch {
	case c.opts.Certificate == nil:
		if cert, err := c.S.EnsureCertificate(); err == nil {
			certPtr = &cert
		} else {
			c.line("Could not make or read your certificate: "+err.Error(), false)
		}
	case *c.opts.Certificate != "":
		cert, err := tls.LoadX509KeyPair(*c.opts.Certificate, *c.opts.Certificate)
		if err != nil {
			return fmt.Errorf("your certificate %s could not be read: %w", *c.opts.Certificate, err)
		}
		certPtr = &cert
	}
	tlsCfg, seen := c.tlsConfig(server, certPtr)
	if c.opts.Insecure {
		tlsCfg.VerifyPeerCertificate = nil
	}

	client, err := gumble.DialWithDialer(&net.Dialer{Timeout: 15 * time.Second}, config, tlsCfg)
	if err != nil {
		var unknown x509.UnknownAuthorityError
		var hostErr x509.HostnameError
		var invalid x509.CertificateInvalidError
		if *seen != "" && server.Fingerprint == "" &&
			(errors.As(err, &unknown) || errors.As(err, &hostErr) || errors.As(err, &invalid)) {
			return &UntrustedCertificateError{Server: server, Fingerprint: *seen, Reason: err}
		}
		return err
	}
	if !c.stillWanted(gen) {
		client.Disconnect()
		return errors.New("connection cancelled")
	}
	return c.afterDial(client, gen)
}

func (c *Core) stillWanted(gen int) bool {
	c.connMu.RLock()
	defer c.connMu.RUnlock()
	return c.wantConnected && c.generation == gen
}

// afterDial opens the sound devices for a new connection (Barnard's
// connect()). gumble delivers OnConnect before this, so transmission is
// started here as well.
func (c *Core) afterDial(client *gumble.Client, gen int) error {
	snap := c.S.Snapshot()
	input, output := snap.InputDevice, snap.OutputDevice
	stream, err := gumbleopenal.New(client, &input, &output, false)
	if err != nil {
		client.Disconnect()
		return fmt.Errorf("sound device: %w", err)
	}
	stream.SetMicVolume(snap.MicVolume, false)
	stream.SetSendMono(snap.SendMono)
	stream.AttachStream(client)
	stream.SetNoiseProcessor(c.noise)
	stream.SetAGCEnabled(snap.AGCEnabled)
	c.applyMonitor(stream)
	stream.SetErrorFunc(func(err error) {
		if err != nil {
			c.line("Microphone: "+err.Error(), true)
		} else {
			c.line("Microphone: working again", true)
		}
	})

	// The stereo encoder is what sends a stereo microphone or a file in
	// stereo. It is kept from one connection to the next, as in Barnard.
	c.fileMu.Lock()
	if c.stereoEncoder == nil {
		c.stereoEncoder = opus.NewStereoEncoder()
	}
	client.SetStereoEncoder(c.stereoEncoder)
	previousFile := c.file
	c.file = fileplayback.New(client)
	c.file.SetErrorFunc(func(err error) {
		client.DisableStereoEncoder()
		if err.Error() == "file playback finished" {
			c.line("The file has finished playing", true)
		} else {
			c.line("File playback: "+err.Error(), true)
		}
		c.changed()
	})
	stream.SetFilePlayer(c.file)
	c.fileMu.Unlock()

	c.connMu.Lock()
	if c.generation != gen || !c.wantConnected {
		c.connMu.Unlock()
		stream.Destroy()
		client.Disconnect()
		return errors.New("connection cancelled")
	}
	previousStream := c.stream
	c.stream = stream
	c.client = client
	c.connected = true
	c.connMu.Unlock()
	if previousFile != nil {
		_ = previousFile.Stop()
	}
	if previousStream != nil {
		previousStream.Destroy()
	}
	if !stream.HasMicrophone() {
		c.line("No microphone was found. You can listen, and send files.", true)
	}
	c.startConfiguredTransmission()
	c.changed()
	return nil
}

// Disconnect ends the connection and stops making it again.
func (c *Core) Disconnect() {
	c.connMu.Lock()
	c.wantConnected = false
	c.generation++
	if c.reconnectStop != nil {
		close(c.reconnectStop)
		c.reconnectStop = nil
	}
	client := c.client
	c.connMu.Unlock()
	if client != nil {
		c.stopRecording(true)
		client.Disconnect()
	}
}

func (c *Core) cleanupConnectionAudio() {
	c.fileMu.Lock()
	if c.file != nil {
		_ = c.file.Stop()
		c.file = nil
	}
	c.fileMu.Unlock()
	c.connMu.Lock()
	stream := c.stream
	c.stream = nil
	c.connMu.Unlock()
	if stream != nil {
		stream.Destroy()
	}
}

func (c *Core) startReconnect(gen int) {
	c.connMu.Lock()
	if !c.wantConnected || c.generation != gen || c.connecting {
		c.connMu.Unlock()
		return
	}
	c.connecting = true
	stop := c.reconnectStop
	server := c.server
	c.connMu.Unlock()
	go func() {
		defer func() {
			c.connMu.Lock()
			c.connecting = false
			c.connMu.Unlock()
			c.changed()
		}()
		for {
			select {
			case <-stop:
				return
			case <-time.After(15 * time.Second):
			}
			if !c.stillWanted(gen) {
				return
			}
			c.line("Connecting again to "+server.Name, false)
			if err := c.dial(server, gen); err == nil {
				return
			} else {
				c.line("Could not connect: "+err.Error(), false)
			}
		}
	}()
}

func (c *Core) shouldStartTransmission() bool {
	snap := c.S.Snapshot()
	return snap.RememberTransmissionState && snap.TransmissionActive
}

func (c *Core) startConfiguredTransmission() {
	if !c.shouldStartTransmission() || c.Transmitting() {
		return
	}
	snap := c.S.Snapshot()
	input := snap.InputDevice
	c.withStream(func(stream *gumbleopenal.Stream) {
		if !stream.HasMicrophone() {
			return
		}
		c.endMicTestForTalking()
		if err := stream.StartSource(&input); err != nil {
			c.line("Could not start talking: "+err.Error(), true)
			return
		}
		c.setTransmitting(true, false)
		c.line("Talking is on, as when you last used Sona Chat", true)
	})
}

// Transmitting reports whether the microphone is on.
func (c *Core) Transmitting() bool {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.tx
}

func (c *Core) setTransmitting(on bool, remember bool) {
	c.stateMu.Lock()
	c.tx = on
	c.stateMu.Unlock()
	if remember && c.S.Snapshot().RememberTransmissionState {
		if err := c.S.Update(func(s *settings.Settings) { s.TransmissionActive = on }); err != nil {
			c.line("Could not save the talking state: "+err.Error(), false)
		}
	}
	c.changed()
}

// listener receives gumble's events for one connection attempt.
type listener struct {
	c   *Core
	gen int
}

func (l *listener) current() bool {
	l.c.connMu.RLock()
	defer l.c.connMu.RUnlock()
	return l.c.generation == l.gen
}

func (l *listener) OnConnect(e *gumble.ConnectEvent) {
	c := l.c
	c.connMu.Lock()
	c.client = e.Client
	c.connMu.Unlock()
	c.stateMu.Lock()
	c.mutedChannels = map[uint32]bool{}
	c.userChannels = map[uint32]uint32{}
	c.stateMu.Unlock()
	c.recMu.Lock()
	c.recordingAllowed = nil
	c.recordingStarting = false
	c.recMu.Unlock()

	var users []*gumble.User
	e.Client.Do(func() {
		for _, u := range e.Client.Users {
			users = append(users, u)
		}
	})
	for _, u := range users {
		c.applyRememberedAudio(u)
		c.rememberUserChannel(u)
	}
	c.serverLimit(e.Client, e.MaximumBitrate)
	name := c.Server().Name
	if name == "" {
		name = e.Client.Conn.RemoteAddr().String()
	}
	channel := ""
	if e.Client.Self != nil && e.Client.Self.Channel != nil {
		channel = e.Client.Self.Channel.Name
	}
	c.line(fmt.Sprintf("Connected to %s, in %s", name, channel), true)
	c.event("connect", "me", "")
	if e.WelcomeMessage != nil {
		if msg := Esc(*e.WelcomeMessage); msg != "" {
			c.line("Welcome message: "+msg, false)
		}
	}
	c.startConfiguredTransmission()
	c.changed()
}

func (l *listener) OnDisconnect(e *gumble.DisconnectEvent) {
	c := l.c
	var reason string
	switch e.Type {
	case gumble.DisconnectError:
		reason = "connection error"
	case gumble.DisconnectKicked:
		reason = "kicked"
	case gumble.DisconnectBanned:
		reason = "banned"
	}
	if e.String != "" {
		reason = Esc(e.String)
	}
	c.stopRecordingForDisconnect()
	c.connMu.Lock()
	mine := c.client == e.Client
	if mine {
		c.connected = false
		c.client = nil
	}
	c.connMu.Unlock()
	if !mine {
		return
	}
	c.cleanupConnectionAudio()
	c.stateMu.Lock()
	c.tx = false
	c.unmuteOnUndeafen = false
	c.transmitOnUndeafen = false
	c.stateMu.Unlock()
	c.event("disconnect", "me", reason)
	if reason == "" || e.Type == gumble.DisconnectUser {
		c.line("Disconnected", true)
	} else {
		c.line("Disconnected: "+reason, true)
	}
	c.changed()
	if e.Type != gumble.DisconnectUser {
		c.startReconnect(l.gen)
	}
}

func (l *listener) OnTextMessage(e *gumble.TextMessageEvent) {
	c := l.c
	sender := "Server"
	if e.Sender != nil {
		sender = e.Sender.Name
	}
	text := Esc(e.Message)
	if c.isPublicTextMessage(e) {
		c.event("msg", sender, text)
		c.line(fmt.Sprintf("%s: %s", sender, text), true)
	} else {
		c.event("pm", sender, text)
		c.line(fmt.Sprintf("Private message from %s: %s", sender, text), true)
	}
}

func (c *Core) isPublicTextMessage(e *gumble.TextMessageEvent) bool {
	if e == nil || e.Client == nil || e.Client.Self == nil || e.Client.Self.Channel == nil {
		return false
	}
	current := e.Client.Self.Channel
	for _, channel := range e.Channels {
		if channel != nil && channel.ID == current.ID {
			return true
		}
	}
	for _, root := range e.Trees {
		for channel := current; channel != nil; channel = channel.Parent {
			if root != nil && channel.ID == root.ID {
				return true
			}
		}
	}
	return false
}

func (c *Core) rememberUserChannel(u *gumble.User) {
	if u == nil || u.Channel == nil {
		return
	}
	c.stateMu.Lock()
	c.userChannels[u.Session] = u.Channel.ID
	c.stateMu.Unlock()
}

func (c *Core) previousChannel(u *gumble.User) (uint32, bool) {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	id, ok := c.userChannels[u.Session]
	return id, ok
}

func (c *Core) isChannelMuted(id uint32) bool {
	c.stateMu.RLock()
	defer c.stateMu.RUnlock()
	return c.mutedChannels[id]
}

func (l *listener) OnUserChange(e *gumble.UserChangeEvent) {
	c := l.c
	u := e.User
	if u == nil {
		return
	}
	c.passwordWorked(e)
	client := e.Client
	self := client.Self
	if e.Type.Has(gumble.UserChangeConnected) || e.Type.Has(gumble.UserChangeChannel) {
		c.applyRememberedAudio(u)
		if u.Channel != nil && c.isChannelMuted(u.Channel.ID) && !u.LocallyMuted() {
			c.setLocalMute(u, true)
		}
	}
	if self != nil && self.Channel != nil {
		current := self.Channel.ID
		prev, hadPrev := c.previousChannel(u)
		switch {
		case e.Type.Has(gumble.UserChangeConnected):
			if u.Channel != nil && u.Channel.ID == current && u != self {
				c.line(fmt.Sprintf("%s joined %s", u.Name, u.Channel.Name), true)
				c.event("join", u.Name, u.Channel.Name)
			}
		case e.Type.Has(gumble.UserChangeDisconnected):
			inChannel := (hadPrev && prev == current) || (!hadPrev && u.Channel != nil && u.Channel.ID == current)
			if inChannel && u != self {
				c.line(fmt.Sprintf("%s left %s", u.Name, self.Channel.Name), true)
				c.event("leave", u.Name, self.Channel.Name)
			}
		case e.Type.Has(gumble.UserChangeChannel) && u == self:
			if u.Channel != nil {
				c.line("You are now in "+u.Channel.Name, true)
			}
		case e.Type.Has(gumble.UserChangeChannel):
			if u.Channel != nil && u.Channel.ID == current && (!hadPrev || prev != current) {
				c.line(fmt.Sprintf("%s joined %s", u.Name, u.Channel.Name), true)
				c.event("join", u.Name, u.Channel.Name)
			} else if hadPrev && prev == current && (u.Channel == nil || u.Channel.ID != current) {
				c.line(fmt.Sprintf("%s left %s", u.Name, self.Channel.Name), true)
				c.event("leave", u.Name, self.Channel.Name)
			}
		}
		// Someone else in this channel muted or deafened themselves.
		if (e.SelfMute != nil || e.SelfDeaf != nil) && u != self && u.Channel != nil && u.Channel.ID == current {
			event, state := "unmute", "unmuted"
			if u.SelfDeafened {
				event, state = "mutedeafen", "muted and deafened"
			} else if u.SelfMuted {
				event, state = "mute", "muted"
			}
			c.line(fmt.Sprintf("%s is now %s", u.Name, state), true)
			c.event(event, u.Name, u.Channel.Name)
		}
	}
	// Talking comes back after undeafening, if it was on before.
	if e.SelfDeaf != nil && self != nil && u.Session == self.Session && !*e.SelfDeaf {
		c.stateMu.Lock()
		again := c.transmitOnUndeafen
		c.transmitOnUndeafen = false
		c.stateMu.Unlock()
		if again {
			go c.SetTalking(true)
		}
	}
	if e.Type.Has(gumble.UserChangeRecording) {
		c.handleRecordingChange(e)
	}
	if e.Type.Has(gumble.UserChangeStats) && u.Stats != nil {
		c.line(FormatUserStats(u), true)
	}
	if e.Type.Has(gumble.UserChangeComment) && u != self {
		if comment := Esc(u.Comment); comment != "" {
			c.line(fmt.Sprintf("Comment of %s: %s", u.Name, comment), false)
		}
	}
	if e.Type.Has(gumble.UserChangeDisconnected) {
		c.stateMu.Lock()
		delete(c.userChannels, u.Session)
		c.stateMu.Unlock()
	} else {
		c.rememberUserChannel(u)
	}
	c.changed()
}

func (l *listener) OnChannelChange(e *gumble.ChannelChangeEvent) {
	if e.Type.Has(gumble.ChannelChangeDescription) && e.Channel != nil {
		if d := Esc(e.Channel.Description); d != "" {
			l.c.line(fmt.Sprintf("Description of %s: %s", e.Channel.Name, d), false)
		}
	}
	l.c.changed()
}

func (l *listener) OnPermissionDenied(e *gumble.PermissionDeniedEvent) {
	var info string
	switch e.Type {
	case gumble.PermissionDeniedOther:
		info = Esc(e.String)
	case gumble.PermissionDeniedPermission:
		info = "you do not have permission"
	case gumble.PermissionDeniedSuperUser:
		info = "the SuperUser cannot be changed"
	case gumble.PermissionDeniedInvalidChannelName:
		info = "that channel name is not allowed"
	case gumble.PermissionDeniedTextTooLong:
		info = "the message is too long"
	case gumble.PermissionDeniedTemporaryChannel:
		info = "not in a temporary channel"
	case gumble.PermissionDeniedMissingCertificate:
		info = "a certificate is needed"
	case gumble.PermissionDeniedInvalidUserName:
		info = "that name is not allowed on this server"
	case gumble.PermissionDeniedChannelFull:
		info = "the channel is full"
	case gumble.PermissionDeniedNestingLimit:
		info = "too many channels inside each other"
	}
	l.c.line("Not allowed: "+info, true)
	l.c.offerChannelPassword(e)
}

func (l *listener) OnUserList(e *gumble.UserListEvent)                       { l.c.gotUserList(e.UserList) }
func (l *listener) OnACL(e *gumble.ACLEvent)                                 { l.c.runPendingACL(e.ACL) }
func (l *listener) OnBanList(e *gumble.BanListEvent)                         { l.c.gotBanList(e.BanList) }
func (l *listener) OnContextActionChange(e *gumble.ContextActionChangeEvent) {}

func (l *listener) OnServerConfig(e *gumble.ServerConfigEvent) {
	l.c.handleRecordingAllowed(e.RecordingAllowed)
	if e.MaximumBitrate != nil && l.current() {
		l.c.serverLimit(e.Client, e.MaximumBitrate)
	}
}
