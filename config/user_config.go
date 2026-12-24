package config

import (
	"fmt"
	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/uiterm"
	"github.com/pelletier/go-toml/v2"
	"io/ioutil"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type Config struct {
	mu     sync.Mutex
	config *exportableConfig
	fn     string
}

type exportableConfig struct {
	Hotkeys                   *Hotkeys
	AudioDriver               *string
	MicVolume                 *float32
	InputDevice               *string
	OutputDevice              *string
	Servers                   []*server
	DefaultServer             *string
	Username                  *string
	NotifyCommand             *string
	NoiseSuppressionEnabled   *bool
	AGCEnabled                *bool
	RememberTransmissionState *bool
	TransmissionActive        *bool
	Certificate               *string
	RecordingFormat           *string
	RecordingDirectory        *string
	// The quality of what you send (Sona Chat's Audio quality): auto,
	// highest, high, medium, low or custom; the custom kilobits; mono
	// sending; the packet length in milliseconds (0: automatic, or the
	// -audio-interval option).
	AudioQuality  *string `toml:",omitempty"`
	AudioBitrate  *int    `toml:",omitempty"`
	SendMono      *bool   `toml:",omitempty"`
	AudioInterval *int    `toml:",omitempty"`
	// Monitor my audio (Sona Chat): on, its volume (0 to 1) and the output
	// the "headphones are best" tip was last said for.
	MonitorAudio      *bool    `toml:",omitempty"`
	MonitorVolume     *float32 `toml:",omitempty"`
	MonitorTipSaidFor *string  `toml:",omitempty"`
}

type server struct {
	Host  string
	Port  int
	Users []*eUser
	// Channel passwords given on this server (Mumble's access tokens),
	// sent again at every connection so those channels stay open.
	Tokens []string `toml:",omitempty"`
}

type eUser struct {
	Username     string
	Boost        uint16
	Volume       float32
	LocallyMuted bool // Changed from Muted to LocallyMuted to match User struct
}

// SaveConfig atomically replaces the persisted configuration. Errors are
// returned so an unavailable directory cannot crash the client.
func (c *Config) SaveConfig() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.saveConfigLocked()
}

func (c *Config) saveConfigLocked() error {
	if err := os.MkdirAll(filepath.Dir(c.fn), 0700); err != nil {
		return err
	}
	data, err := toml.Marshal(c.config)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(c.fn), filepath.Base(c.fn)+".tmp-")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, c.fn)
}

func key(k uiterm.Key) *uiterm.Key {
	return &k
}

func (c *Config) LoadConfig() {
	var jc exportableConfig
	jc = exportableConfig{}
	jc.Hotkeys = &Hotkeys{}
	if fileExists(c.fn) {
		var data []byte
		data = readFile(c.fn)
		if data != nil {
			err := toml.Unmarshal(data, &jc)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error parsing \"%s\".\n%s\n", c.fn, err.Error())
				os.Exit(1)
			}
		}
	}
	c.config = &jc
	c.ensureHotkeys()
	if c.config.MicVolume == nil {
		micvol := float32(1.0)
		jc.MicVolume = &micvol
	}
	if c.config.AudioDriver == nil {
		driver := string("")
		jc.AudioDriver = &driver
	}
	if c.config.InputDevice == nil {
		idev := string("")
		jc.InputDevice = &idev
	}
	if c.config.OutputDevice == nil {
		odev := string("")
		jc.OutputDevice = &odev
	}
	if c.config.DefaultServer == nil {
		defaultServer := string("localhost:64738")
		jc.DefaultServer = &defaultServer
	}
	if c.config.Username == nil {
		username := string("")
		jc.Username = &username
	}
	if c.config.NotifyCommand == nil {
		ncmd := defaultNotifyCommand()
		jc.NotifyCommand = &ncmd
	}
	if c.config.NoiseSuppressionEnabled == nil {
		enabled := false
		jc.NoiseSuppressionEnabled = &enabled
	}
	if c.config.AGCEnabled == nil {
		// AGC has always been active for the microphone, so keep it on by default.
		enabled := true
		jc.AGCEnabled = &enabled
	}
	if c.config.RememberTransmissionState == nil {
		enabled := false
		jc.RememberTransmissionState = &enabled
	}
	if c.config.TransmissionActive == nil {
		active := false
		jc.TransmissionActive = &active
	}
	if c.config.Certificate == nil {
		cert := string("")
		jc.Certificate = &cert
	}
	if c.config.RecordingFormat == nil {
		format := string("flac")
		jc.RecordingFormat = &format
	}
	if c.config.RecordingDirectory == nil {
		dir := string("~/Audio")
		jc.RecordingDirectory = &dir
	}
}

func (c *Config) ensureHotkeys() {
	if c.config.Hotkeys == nil {
		c.config.Hotkeys = &Hotkeys{}
	}
	defaults := Hotkeys{
		Talk:                   key(uiterm.KeyCtrlT),
		VolumeDown:             key(uiterm.KeyArrowLeft),
		VolumeUp:               key(uiterm.KeyArrowRight),
		VolumeReset:            key(uiterm.KeyBackspace),
		MuteToggle:             key(uiterm.KeyM),
		RecordToggle:           key(uiterm.KeyCtrlR),
		Exit:                   key(uiterm.KeyCtrlQ),
		ToggleTimestamps:       key(uiterm.KeyF3),
		SwitchViews:            key(uiterm.KeyTab),
		ClearOutput:            key(uiterm.KeyCtrlL),
		ScrollUp:               key(uiterm.KeyPgup),
		ScrollDown:             key(uiterm.KeyPgdn),
		ScrollToTop:            key(uiterm.KeyHome),
		ScrollToBottom:         key(uiterm.KeyEnd),
		AdminMenu:              key(uiterm.KeyF10),
		HelpMenu:               key(uiterm.KeyF1),
		NoiseSuppressionToggle: key(uiterm.KeyF9),
		AGCToggle:              key(uiterm.KeyF12),
		SelfMuteToggle:         key(uiterm.KeyAltM),
		SelfDeafenToggle:       key(uiterm.KeyAltD),
	}
	hotkeys := c.config.Hotkeys
	if hotkeys.Talk == nil {
		hotkeys.Talk = defaults.Talk
	}
	if hotkeys.VolumeDown == nil {
		hotkeys.VolumeDown = defaults.VolumeDown
	}
	if hotkeys.VolumeUp == nil {
		hotkeys.VolumeUp = defaults.VolumeUp
	}
	if hotkeys.VolumeReset == nil {
		hotkeys.VolumeReset = defaults.VolumeReset
	}
	if hotkeys.MuteToggle == nil {
		hotkeys.MuteToggle = defaults.MuteToggle
	}
	if hotkeys.RecordToggle == nil {
		hotkeys.RecordToggle = defaults.RecordToggle
	}
	if hotkeys.Exit == nil {
		hotkeys.Exit = defaults.Exit
	}
	if hotkeys.ToggleTimestamps == nil {
		hotkeys.ToggleTimestamps = defaults.ToggleTimestamps
	}
	if hotkeys.SwitchViews == nil {
		hotkeys.SwitchViews = defaults.SwitchViews
	}
	if hotkeys.ClearOutput == nil {
		hotkeys.ClearOutput = defaults.ClearOutput
	}
	if hotkeys.ScrollUp == nil {
		hotkeys.ScrollUp = defaults.ScrollUp
	}
	if hotkeys.ScrollDown == nil {
		hotkeys.ScrollDown = defaults.ScrollDown
	}
	if hotkeys.ScrollToTop == nil {
		hotkeys.ScrollToTop = defaults.ScrollToTop
	}
	if hotkeys.ScrollToBottom == nil {
		hotkeys.ScrollToBottom = defaults.ScrollToBottom
	}
	if hotkeys.AdminMenu == nil {
		hotkeys.AdminMenu = defaults.AdminMenu
	}
	if hotkeys.HelpMenu == nil {
		if !hotkeyAlreadyUsed(hotkeys, *defaults.HelpMenu) {
			hotkeys.HelpMenu = defaults.HelpMenu
		}
	}
	if hotkeys.NoiseSuppressionToggle == nil {
		hotkeys.NoiseSuppressionToggle = defaults.NoiseSuppressionToggle
	}
	if hotkeys.AGCToggle == nil {
		hotkeys.AGCToggle = defaults.AGCToggle
	}
	if hotkeys.SelfMuteToggle == nil {
		hotkeys.SelfMuteToggle = defaults.SelfMuteToggle
	}
	if hotkeys.SelfDeafenToggle == nil {
		hotkeys.SelfDeafenToggle = defaults.SelfDeafenToggle
	}
}

func hotkeyAlreadyUsed(hotkeys *Hotkeys, wanted uiterm.Key) bool {
	bindings := []*uiterm.Key{
		hotkeys.Talk, hotkeys.VolumeDown, hotkeys.VolumeUp, hotkeys.VolumeReset,
		hotkeys.MuteToggle, hotkeys.RecordToggle, hotkeys.Exit, hotkeys.ToggleTimestamps,
		hotkeys.SwitchViews, hotkeys.ClearOutput, hotkeys.ScrollUp, hotkeys.ScrollDown,
		hotkeys.ScrollToTop, hotkeys.ScrollToBottom, hotkeys.AdminMenu,
		hotkeys.NoiseSuppressionToggle, hotkeys.AGCToggle, hotkeys.SelfMuteToggle,
		hotkeys.SelfDeafenToggle,
	}
	for _, binding := range bindings {
		if binding != nil && *binding == wanted {
			return true
		}
	}
	return false
}

func (c *Config) findServer(address string) *server {
	if c.config.Servers == nil {
		c.config.Servers = make([]*server, 0)
	}
	host, port := makeHostPort(address)
	var t *server
	for _, s := range c.config.Servers {
		if s.Port == port && s.Host == host {
			t = s
			break
		}
	}
	if t == nil {
		t = &server{
			Host: host,
			Port: port,
		}
		c.config.Servers = append(c.config.Servers, t)
	}
	return t
}

func (c *Config) findUser(address string, username string) *eUser {
	var s *server
	s = c.findServer(address)
	if s.Users == nil {
		s.Users = make([]*eUser, 0)
	}
	var t *eUser
	for _, u := range s.Users {
		if u.Username == username {
			t = u
			break
		}
	}
	if t == nil {
		t = &eUser{
			Username:     username,
			Boost:        uint16(1),
			Volume:       1.0,
			LocallyMuted: false, // Initialize local mute state
		}
		s.Users = append(s.Users, t)
	}
	return t
}

func (c *Config) ToggleMute(u *gumble.User) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	j := c.findUser(u.GetClient().Config.Address, u.Name)
	j.LocallyMuted = !j.LocallyMuted
	u.SetLocallyMuted(j.LocallyMuted)
	return c.saveConfigLocked()
}

// ResetUserAudio restores and saves the default incoming audio settings for
// each user on the given server.
func (c *Config) ResetUserAudio(address string, users []*gumble.User) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, u := range users {
		if u == nil {
			continue
		}
		storedUser := c.findUser(address, u.Name)
		storedUser.Boost = 1
		storedUser.Volume = 1.0
		storedUser.LocallyMuted = false
		u.SetBoost(1)
		u.SetVolume(1.0)
		u.SetLocallyMuted(false)
	}
	return c.saveConfigLocked()
}

func (c *Config) SetMicVolume(v float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := float32(v)
	c.config.MicVolume = &t
}

func (c *Config) GetMicVolume() float32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.MicVolume == nil {
		return 1.0
	}
	return *c.config.MicVolume
}

func (c *Config) GetHotkeys() *Hotkeys {
	return c.config.Hotkeys
}

func (c *Config) GetNotifyCommand() *string {
	return c.config.NotifyCommand
}

func (c *Config) GetAudioDriver() string {
	if c.config.AudioDriver == nil {
		return ""
	}
	return *c.config.AudioDriver
}

func (c *Config) GetInputDevice() *string {
	return c.config.InputDevice
}

func (c *Config) GetOutputDevice() *string {
	return c.config.OutputDevice
}

func (c *Config) GetDefaultServer() *string {
	return c.config.DefaultServer
}

func (c *Config) GetUsername() *string {
	return c.config.Username
}

func (c *Config) GetCertificate() *string {
	return c.config.Certificate
}

func (c *Config) GetNoiseSuppressionEnabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.NoiseSuppressionEnabled == nil {
		return false
	}
	return *c.config.NoiseSuppressionEnabled
}

func (c *Config) SetNoiseSuppressionEnabled(enabled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.NoiseSuppressionEnabled = &enabled
	return c.saveConfigLocked()
}

func (c *Config) GetAGCEnabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.AGCEnabled == nil {
		return true
	}
	return *c.config.AGCEnabled
}

func (c *Config) SetAGCEnabled(enabled bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.AGCEnabled = &enabled
	return c.saveConfigLocked()
}

func (c *Config) GetRememberTransmissionState() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.RememberTransmissionState == nil {
		return false
	}
	return *c.config.RememberTransmissionState
}

func (c *Config) SetRememberTransmissionState(enabled, transmissionActive bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.RememberTransmissionState = &enabled
	if !enabled {
		transmissionActive = false
	}
	c.config.TransmissionActive = &transmissionActive
	return c.saveConfigLocked()
}

func (c *Config) GetTransmissionActive() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.TransmissionActive == nil {
		return false
	}
	return *c.config.TransmissionActive
}

func (c *Config) SetTransmissionActive(active bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.TransmissionActive = &active
	return c.saveConfigLocked()
}

func (c *Config) GetRecordingFormat() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.RecordingFormat == nil {
		return "flac"
	}
	return strings.ToLower(strings.TrimSpace(*c.config.RecordingFormat))
}

func (c *Config) GetRecordingDirectory() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.RecordingDirectory == nil {
		return resolvePath("~/Audio")
	}
	return resolvePath(*c.config.RecordingDirectory)
}

func (c *Config) UpdateUser(u *gumble.User) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var j *eUser
	var uc *gumble.Client
	uc = u.GetClient()
	if uc != nil {
		j = c.findUser(uc.Config.Address, u.Name)
		u.SetBoost(j.Boost)
		u.SetVolume(j.Volume)
		u.SetLocallyMuted(j.LocallyMuted) // Update LocallyMuted state from config
		if u.Boost() < 1 {
			u.SetBoost(1)
		}
	}
}

func (c *Config) UpdateConfig(u *gumble.User) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var j *eUser
	j = c.findUser(u.GetClient().Config.Address, u.Name)
	j.Boost = u.Boost()
	j.Volume = u.Volume()
	j.LocallyMuted = u.LocallyMuted() // Save LocallyMuted state to config
}

// RequireConfigFile verifies that an explicitly requested configuration file
// exists and is a regular file. The default configuration remains optional.
func RequireConfigFile(fn string) error {
	path := resolvePath(fn)
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("config file %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("config file %q is not a regular file", path)
	}
	return nil
}

func NewConfig(fn *string) *Config {
	var c *Config
	c = &Config{}
	c.fn = resolvePath(*fn)
	c.LoadConfig()
	return c
}

func readFile(path string) []byte {
	if !fileExists(path) {
		return nil
	}
	dat, err := ioutil.ReadFile(path)
	if err != nil {
		return nil
	}
	return dat
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir()
}

func resolvePath(path string) string {
	if strings.HasPrefix(path, "~/") || strings.Contains(path, "$HOME") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			panic(err)
		}
		if strings.Contains(path, "$HOME") {
			path = strings.Replace(path, "$HOME", homeDir, 1)
		} else {
			path = strings.Replace(path, "~", homeDir, 1)
		}
	}
	return path
}

func makeHostPort(addr string) (string, int) {
	// SplitHostPort correctly handles bracketed IPv6. Invalid or portless
	// addresses stay usable as a host with Mumble's default port instead of
	// crashing configuration operations.
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return strings.Trim(addr, "[]"), 64738
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return host, 64738
	}
	return host, port
}

func Log(s string) {
	log(s)
}

func log(s string) {
	s += "\n"
	f, err := os.OpenFile("log.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		panic(err)
	}
	if _, err := f.Write([]byte(s)); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}
}

// GetTokens returns the channel passwords saved for a server.
func (c *Config) GetTokens(address string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.findServer(address).Tokens...)
}

// AddToken saves a channel password for a server and returns them all.
func (c *Config) AddToken(address, token string) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.findServer(address)
	for _, t := range s.Tokens {
		if t == token {
			return append([]string(nil), s.Tokens...), nil
		}
	}
	s.Tokens = append(s.Tokens, token)
	return append([]string(nil), s.Tokens...), c.saveConfigLocked()
}

// ---- for Sona Chat's Linux engine (cmd/sona-chat-engine) ----
//
// The engine is Sona Chat's own core (package core, the same as the Windows
// window) and keeps the person's settings in this file, so that the window
// and terminal Barnard share one ~/.barnard.toml as before.

// UserAudio is the remembered volume and mute of one person on one server.
type UserAudio struct {
	Host         string
	Port         int
	Username     string
	Boost        uint16
	Volume       float32
	LocallyMuted bool
}

// AllUserAudio lists every person remembered on every server.
func (c *Config) AllUserAudio() []UserAudio {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []UserAudio
	for _, s := range c.config.Servers {
		if s == nil {
			continue
		}
		for _, u := range s.Users {
			if u == nil {
				continue
			}
			out = append(out, UserAudio{Host: s.Host, Port: s.Port, Username: u.Username,
				Boost: u.Boost, Volume: u.Volume, LocallyMuted: u.LocallyMuted})
		}
	}
	return out
}

// AllTokens lists the channel passwords saved for each server, by
// host:port.
func (c *Config) AllTokens() map[string][]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string][]string{}
	for _, s := range c.config.Servers {
		if s == nil || len(s.Tokens) == 0 {
			continue
		}
		address := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
		out[address] = append([]string(nil), s.Tokens...)
	}
	return out
}

// SetUserAudio remembers one person's volume and mute, without saving.
func (c *Config) SetUserAudio(address, username string, boost uint16, volume float32, muted bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	u := c.findUser(address, username)
	u.Boost, u.Volume, u.LocallyMuted = boost, volume, muted
}

// SetToken keeps a channel password for a server, once, without saving.
func (c *Config) SetToken(address, token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.findServer(address)
	for _, t := range s.Tokens {
		if t == token {
			return
		}
	}
	s.Tokens = append(s.Tokens, token)
}

// SetAudioState sets the microphone level and the switches the engine
// changes, without saving.
func (c *Config) SetAudioState(micVolume float32, noise, agc, remember, transmitting bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.MicVolume = &micVolume
	c.config.NoiseSuppressionEnabled = &noise
	c.config.AGCEnabled = &agc
	c.config.RememberTransmissionState = &remember
	if !remember {
		transmitting = false
	}
	c.config.TransmissionActive = &transmitting
}

// AudioQuality is the quality of what you send, as kept in the file:
// choice ("" when not set), custom kilobits, mono sending and the packet
// length in milliseconds (0 when not set).
func (c *Config) GetAudioQuality() (choice string, kbps int, mono bool, intervalMs int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.AudioQuality != nil {
		choice = *c.config.AudioQuality
	}
	if c.config.AudioBitrate != nil {
		kbps = *c.config.AudioBitrate
	}
	if c.config.SendMono != nil {
		mono = *c.config.SendMono
	}
	if c.config.AudioInterval != nil {
		intervalMs = *c.config.AudioInterval
	}
	return
}

// SetAudioQuality keeps the quality of what you send, without saving.
// Settings at their first values are left out of the file.
func (c *Config) SetAudioQuality(choice string, kbps int, mono bool, intervalMs int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.AudioQuality, c.config.AudioBitrate, c.config.SendMono, c.config.AudioInterval = nil, nil, nil, nil
	if choice != "" && choice != "auto" {
		c.config.AudioQuality = &choice
	}
	if kbps > 0 {
		c.config.AudioBitrate = &kbps
	}
	if mono {
		c.config.SendMono = &mono
	}
	if intervalMs > 0 {
		c.config.AudioInterval = &intervalMs
	}
}

// GetMonitor is Monitor my audio as kept in the file: on (off when not
// set), the volume (1 when not set) and the output the headphones tip was
// said for.
func (c *Config) GetMonitor() (on bool, volume float32, tipSaidFor string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	volume = 1
	if c.config.MonitorAudio != nil {
		on = *c.config.MonitorAudio
	}
	if c.config.MonitorVolume != nil && *c.config.MonitorVolume >= 0 && *c.config.MonitorVolume <= 1 {
		volume = *c.config.MonitorVolume
	}
	if c.config.MonitorTipSaidFor != nil {
		tipSaidFor = *c.config.MonitorTipSaidFor
	}
	return
}

// SetMonitor keeps Monitor my audio, without saving. Settings at their
// first values (off, full volume, no tip said) are left out of the file.
func (c *Config) SetMonitor(on bool, volume float32, tipSaidFor string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.MonitorAudio, c.config.MonitorVolume, c.config.MonitorTipSaidFor = nil, nil, nil
	if on {
		c.config.MonitorAudio = &on
	}
	if volume >= 0 && volume < 1 {
		c.config.MonitorVolume = &volume
	}
	if tipSaidFor != "" {
		c.config.MonitorTipSaidFor = &tipSaidFor
	}
}

// Path is the settings file.
func (c *Config) Path() string { return c.fn }

// ResolvePath puts the home folder in for ~/ and $HOME, as Barnard does.
func ResolvePath(path string) string { return resolvePath(path) }
