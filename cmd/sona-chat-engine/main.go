// sona-chat-engine is Sona Chat for Linux without a window of its own: the
// same core as the Windows window (package core: the connection, stereo
// sound both ways, noise suppression, file playback, recording, event
// sounds, channels, passwords, roles and permissions), driven by Sona's
// Linux window (sona-chat, also sona-barnard) over a control link, and by
// scripts over a command pipe.
//
// It takes terminal Barnard's own options, so the window, Sona Assist and
// scripts start it as they started Barnard, and it keeps the person's
// settings where Barnard keeps them (~/.barnard.toml): the window and
// terminal Barnard share them.
//
//	sona-chat-engine -server HOST[:PORT] [-username NAME] [-channel NAME]
//	    [-certificate FILE] [-insecure] [-password-file FILE] [-auto-transmit]
//	    [-gui-fd N] [-fifo PATH] [-sound-volume PERCENT] ...
//	sona-chat-engine -list_devices
//	sona-chat-engine -mic-test [-gui-fd N]
//
// -mic-test connects to no server: it runs Test my microphone (you hear
// yourself as you would be sent; nothing is sent), for the window when it
// is not connected. "mictest off" ends the test and the engine.
//
// The control link (-gui-fd) is the one Barnard has (gui.go), version 2:
// see link.go. The command pipe (-fifo PATH) takes the same commands, one
// per line, for example from a script:
//
//	echo "say Hello from a script" > PATH
//	echo toggle > PATH
package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"git.stormux.org/storm/barnard/config"
	"git.stormux.org/storm/barnard/core"
	"git.stormux.org/storm/barnard/gumble/go-openal/openal"
	_ "git.stormux.org/storm/barnard/gumble/opus"
	barnlog "git.stormux.org/storm/barnard/log"
	"git.stormux.org/storm/barnard/settings"
)

var version = "dev"

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func listDevices() {
	show := func(name string, items []string) {
		if items == nil {
			fmt.Printf("no items for %s\n", name)
		}
		fmt.Println(name)
		for _, d := range items {
			fmt.Println(d)
		}
	}
	outputs := openal.GetStrings(openal.AllDevicesSpecifier)
	if len(outputs) == 0 {
		outputs = openal.GetStrings(openal.DeviceSpecifier)
	}
	show("All outputs:", outputs)
	show("Inputs:", openal.GetStrings(openal.CaptureDeviceSpecifier))
}

// readPassword reads a server password file as Barnard does: one line.
func readPassword(password, file string) (string, error) {
	if file == "" {
		return password, nil
	}
	if password != "" {
		return "", errors.New("password and password-file cannot be used together")
	}
	info, err := os.Stat(file)
	if err != nil {
		return "", fmt.Errorf("read password file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return "", errors.New("password file must be a small regular file")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("read password file: %w", err)
	}
	text := strings.TrimRight(string(data), "\r\n")
	if strings.ContainsAny(text, "\r\n") {
		return "", errors.New("password file must contain exactly one line")
	}
	return text, nil
}

// serverOf turns HOST, HOST:PORT or [IPv6]:PORT into a server.
func serverOf(address string) settings.SavedServer {
	address = strings.TrimSpace(address)
	host, port := address, 64738
	if h, p, err := net.SplitHostPort(address); err == nil {
		if n, err := strconv.Atoi(p); err == nil && n > 0 && n < 65536 {
			host, port = h, n
		}
	}
	host = strings.Trim(host, "[]")
	s := settings.SavedServer{Host: host, Port: port}
	s.Name = s.Address()
	return s
}

// soundScriptCommand is a notify command that only plays Barnard's sounds
// (barnard-sound.sh). The engine plays the same sounds itself, on the
// output the person chose, at the volume chosen in the window, as the
// Windows window does, instead of running the script.
func soundScriptCommand(command string) bool {
	return strings.Contains(command, "barnard-sound.sh")
}

func main() {
	serverFlag := flag.String("server", "", "the server to connect to, HOST[:PORT]")
	username := flag.String("username", "", "your name on the server")
	password := flag.String("password", "", "the server's password")
	passwordFile := flag.String("password-file", "", "read the server password from a file")
	insecure := flag.Bool("insecure", false, "skip the check of the server's certificate")
	fingerprint := flag.String("trust-fingerprint", "", "trust the server's own certificate with this SHA-256 fingerprint (hex)")
	certificate := flag.String("certificate", "", "your certificate (PEM with its key); \"\" for none")
	cfgPath := flag.String("config", "~/.barnard.toml", "the settings file, shared with terminal Barnard")
	audioDriver := flag.String("audio-driver", "", "OpenAL backend: pipewire, pulse, alsa or jack")
	listDevicesFlag := flag.Bool("list_devices", false, "list the sound devices and exit")
	fifo := flag.String("fifo", "", "a command pipe: commands, one per line, as on the control link")
	guiFd := flag.Int("gui-fd", -1, "file descriptor of the window's control link")
	buffers := flag.Int("buffers", 16, "number of audio buffers")
	audioInterval := flag.Int("audio-interval", 10, "outgoing audio packet length in ms (10, 20, 40 or 60) when the settings' AudioInterval is automatic")
	jitterBuffer := flag.Int("jitter-buffer", 40, "incoming audio buffer in ms (0, 20, 40 or 60)")
	noiseFlag := flag.Bool("noise-suppression", false, "turn noise suppression on")
	autoTransmit := flag.Bool("auto-transmit", false, "start talking once connected")
	channel := flag.String("channel", os.Getenv("SONA_CHAT_CHANNEL"), "the channel to go into once connected (a name, or a path such as Games/Poker)")
	tcpOnly := flag.Bool("tcp", false, "send the sound through the TCP connection, not UDP")
	soundVolume := flag.Int("sound-volume", 50, "volume of the event sounds, percent (0: none)")
	logLevel := flag.String("log", "warn", "log level: debug, info, warn, error")
	logFile := flag.String("logfile", "", "write logs to this file")
	noSave := flag.Bool("no-save", false, "read the settings but never write them (a second window beside the usual one)")
	showVersion := flag.Bool("version", false, "say the version and exit")
	micTest := flag.Bool("mic-test", false, "connect to no server: test the microphone (you hear yourself; nothing is sent)")
	flag.Parse()

	if *showVersion {
		fmt.Println("sona-chat-engine", version)
		return
	}
	set := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { set[f.Name] = true })

	switch *audioInterval {
	case 10, 20, 40, 60:
	default:
		fail("audio-interval must be 10, 20, 40 or 60")
	}
	switch *jitterBuffer {
	case 0, 20, 40, 60:
	default:
		fail("jitter-buffer must be 0, 20, 40 or 60")
	}
	if *buffers <= 0 || *buffers > 64 {
		fail("buffers must be between 1 and 64")
	}

	if *logFile != "" {
		levels := map[string]barnlog.Level{"debug": barnlog.LevelDebug, "info": barnlog.LevelInfo,
			"warn": barnlog.LevelWarn, "error": barnlog.LevelError}
		level, ok := levels[strings.ToLower(*logLevel)]
		if !ok {
			level = barnlog.LevelWarn
		}
		if f, err := os.OpenFile(*logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600); err == nil {
			barnlog.SetLogger(barnlog.NewWriterLogger(f, level))
		}
	}

	if set["config"] {
		if err := config.RequireConfigFile(*cfgPath); err != nil {
			fail("%v", err)
		}
	}
	cfg := config.NewConfig(cfgPath)

	driver := strings.TrimSpace(*audioDriver)
	if driver == "" {
		driver = os.Getenv("ALSOFT_DRIVERS")
	}
	if driver == "" && os.Getenv("PULSE_SERVER") != "" {
		driver = "pulse"
	}
	if driver == "" {
		driver = strings.TrimSpace(cfg.GetAudioDriver())
	}
	if driver != "" {
		os.Setenv("ALSOFT_DRIVERS", driver)
	}
	if os.Getenv("ALSOFT_LOGLEVEL") == "" {
		os.Setenv("ALSOFT_LOGLEVEL", "0")
	}
	if *listDevicesFlag {
		listDevices()
		return
	}

	address := *serverFlag
	if !set["server"] {
		if d := cfg.GetDefaultServer(); d != nil {
			address = *d
		}
	}
	if strings.TrimSpace(address) == "" && !*micTest {
		fail("no server given (-server HOST[:PORT])")
	}
	server := serverOf(address)
	name := *username
	if !set["username"] {
		if u := cfg.GetUsername(); u != nil {
			name = *u
		}
	}
	server.Username = strings.TrimSpace(name)
	pw, err := readPassword(*password, *passwordFile)
	if err != nil {
		fail("%v", err)
	}
	server.Password = pw
	server.Fingerprint = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(*fingerprint), ":", ""))

	// The certificate: -certificate (also "" for none, as Sona Assist's
	// voice help asks), else the settings' own, else none. Never one made
	// up here: a new certificate would be a new person to the server.
	cert := *certificate
	if !set["certificate"] {
		if c := cfg.GetCertificate(); c != nil {
			cert = *c
		}
	}
	cert = strings.TrimSpace(cert)
	if cert != "" {
		cert = config.ResolvePath(cert)
	}

	notify := ""
	if n := cfg.GetNotifyCommand(); n != nil {
		notify = *n
	}
	eventSounds := false
	if soundScriptCommand(notify) {
		notify, eventSounds = "", true
	}
	if *soundVolume <= 0 {
		eventSounds = false
	}
	vol := float32(*soundVolume) / 100
	if vol > 1 {
		vol = 1
	}

	inDev, outDev := "", ""
	if d := cfg.GetInputDevice(); d != nil {
		inDev = *d
	}
	if d := cfg.GetOutputDevice(); d != nil {
		outDev = *d
	}
	quality, kbps, mono, intervalMs := cfg.GetAudioQuality()
	monitorOn, monitorVolume, monitorTip := cfg.GetMonitor()
	data := settings.Data{
		MonitorAudio:              monitorOn,
		MonitorVolume:             monitorVolume,
		MonitorTipSaidFor:         monitorTip,
		AudioQuality:              quality,
		AudioBitrate:              kbps,
		SendMono:                  mono,
		AudioInterval:             intervalMs,
		Username:                  server.Username,
		DefaultServer:             server.Address(),
		AudioDriver:               driver,
		MicVolume:                 cfg.GetMicVolume(),
		InputDevice:               inDev,
		OutputDevice:              outDev,
		NoiseSuppressionEnabled:   cfg.GetNoiseSuppressionEnabled() || *noiseFlag,
		AGCEnabled:                cfg.GetAGCEnabled(),
		RememberTransmissionState: cfg.GetRememberTransmissionState(),
		TransmissionActive:        cfg.GetTransmissionActive(),
		Certificate:               cert,
		RecordingFormat:           cfg.GetRecordingFormat(),
		RecordingDirectory:        cfg.GetRecordingDirectory(),
		NotifyCommand:             notify,
		EventSounds:               eventSounds,
		SoundVolume:               vol,
		SpeakEvents:               true,
	}
	// Barnard's settings file is written again only when something changes,
	// in Barnard's own layout (package config), so terminal Barnard reads
	// it as before.
	s := settings.NewWithSaver(data, func(d settings.Data) error {
		if *noSave {
			return nil
		}
		cfg.SetAudioState(d.MicVolume, d.NoiseSuppressionEnabled, d.AGCEnabled,
			d.RememberTransmissionState, d.TransmissionActive)
		d.EachUserAudio(func(addr, user string, a settings.UserAudio) {
			cfg.SetUserAudio(addr, user, a.Boost, a.Volume, a.LocallyMuted)
		})
		d.EachToken(func(addr, token string) { cfg.SetToken(addr, token) })
		cfg.SetAudioQuality(d.AudioQuality, d.AudioBitrate, d.SendMono, d.AudioInterval)
		cfg.SetMonitor(d.MonitorAudio, d.MonitorVolume, d.MonitorTipSaidFor)
		return cfg.SaveConfig()
	})
	for _, a := range cfg.AllUserAudio() {
		addr := net.JoinHostPort(a.Host, strconv.Itoa(a.Port))
		s.SeedUserAudio(addr, a.Username, settings.UserAudio{Boost: a.Boost, Volume: a.Volume, LocallyMuted: a.LocallyMuted})
	}
	for addr, tokens := range cfg.AllTokens() {
		for _, t := range tokens {
			s.SeedToken(addr, t)
		}
	}
	if *noiseFlag && !cfg.GetNoiseSuppressionEnabled() {
		_ = s.Save()
	}

	e := newEngine(s, server)
	e.c = core.New(s, e, core.Options{
		AudioInterval: time.Duration(*audioInterval) * time.Millisecond,
		JitterBuffer:  time.Duration(*jitterBuffer) * time.Millisecond,
		Buffers:       *buffers,
		DisableUDP:    *tcpOnly,
		Certificate:   &cert,
		Insecure:      *insecure,
	})

	commands := make(chan string, 64)
	if *guiFd >= 0 {
		if err := e.openLink(*guiFd, commands); err != nil {
			fail("%v", err)
		}
	}
	if *fifo != "" {
		if err := startFIFO(*fifo, commands); err != nil {
			fail("command pipe: %v", err)
		}
		e.fifoPath = *fifo
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		<-signals
		commands <- "exit"
	}()

	e.send(map[string]any{"t": "hello", "version": protocolVersion, "engine": "sona-chat-engine " + version})
	go e.publishLoop()

	if *micTest {
		// No server: only Test my microphone. The engine ends with the
		// test ("mictest off", or the window closing its link), and at
		// once if the test cannot start (it says why).
		e.server = settings.SavedServer{}
		e.c.SetMicTest(true)
		if !e.c.MicTesting() {
			e.quit(1, "Test my microphone could not start")
		}
		for cmd := range commands {
			if e.handle(cmd) || !e.c.MicTesting() {
				break
			}
		}
		e.publish(true)
		e.quit(0, "")
	}

	connected := make(chan error, 1)
	e.c.Connect(server, func(err error) { connected <- err })
	go func() {
		err := <-connected
		if err != nil {
			var untrusted *core.UntrustedCertificateError
			if errors.As(err, &untrusted) {
				e.send(map[string]any{"t": "untrusted", "fingerprint": untrusted.Fingerprint})
				err = fmt.Errorf("x509: the server's certificate is not trusted (%v), fingerprint %s", untrusted.Reason, untrusted.Fingerprint)
			}
			e.quit(1, "Could not connect to "+server.Address()+": "+err.Error())
			return
		}
		if ch := strings.TrimSpace(*channel); ch != "" {
			e.joinStart(ch)
		}
		if *autoTransmit {
			e.c.SetTalking(true)
		}
	}()

	for cmd := range commands {
		if e.handle(cmd) {
			break
		}
	}
	e.quit(0, "")
}
