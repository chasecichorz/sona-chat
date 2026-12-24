// Package settings holds Sona Chat's settings file, sona-chat.toml in
// %APPDATA%\Sona Chat. The names follow Barnard's own .barnard.toml where the
// two programs share a setting, and the first settings are the ones Sona
// ships for Barnard (sona/voice-chat/barnard.toml), with keys written the
// Windows way.
package settings

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/pelletier/go-toml/v2"
)

// SavedServer is one entry in the Servers list of the window.
type SavedServer struct {
	Name     string
	Host     string
	Port     int
	Username string `toml:",omitempty"` // empty: use the main Username
	Password string `toml:",omitempty"`
	// Fingerprint is the SHA-256 of a server certificate the person chose
	// to trust although Windows does not (a self-made certificate).
	Fingerprint string `toml:",omitempty"`
}

// Address is host:port.
func (s SavedServer) Address() string {
	port := s.Port
	if port <= 0 {
		port = 64738
	}
	return net.JoinHostPort(strings.Trim(s.Host, "[]"), strconv.Itoa(port))
}

// Hotkeys are the keys inside Barnard's window. Talk, RecordToggle and the
// others in the menus work anywhere in the window. VolumeDown, VolumeUp,
// VolumeReset and MuteToggle work in the list of channels and people.
type Hotkeys struct {
	Talk                   string
	VolumeDown             string
	VolumeUp               string
	VolumeReset            string
	MuteToggle             string
	RecordToggle           string
	Exit                   string
	ToggleTimestamps       string
	ClearOutput            string
	HelpMenu               string
	NoiseSuppressionToggle string
	AGCToggle              string
	SelfMuteToggle         string
	SelfDeafenToggle       string
	PlayFile               string
	StopFile               string
	PrivateMessage         string
	Status                 string
	// Monitor my audio on or off, Test my microphone on or off, and the
	// monitor's volume.
	MonitorToggle     string
	MicTestToggle     string
	MonitorVolumeUp   string
	MonitorVolumeDown string
}

// TalkKey is the key that starts and stops talking from any program.
type TalkKey struct {
	Enabled bool
	Key     string
	// Hold: talk only while the key is held down. Otherwise one press
	// starts talking and the next press stops.
	Hold bool
}

// userAudio and serverAudio keep Barnard's own layout for the volume and
// mute of each person on each server.
type userAudio struct {
	Username     string
	Boost        uint16
	Volume       float32
	LocallyMuted bool
}

type serverAudio struct {
	Host  string
	Port  int
	Users []*userAudio
	// Channel passwords that worked on this server (Mumble's access
	// tokens), sent at every connection. The same field as Barnard's.
	Tokens []string `toml:",omitempty"`
}

// Data is everything in the settings file.
type Data struct {
	Username                  string
	DefaultServer             string
	SavedServers              []SavedServer
	AudioDriver               string
	MicVolume                 float32
	InputDevice               string
	OutputDevice              string
	NoiseSuppressionEnabled   bool
	AGCEnabled                bool
	RememberTransmissionState bool
	TransmissionActive        bool
	Certificate               string
	RecordingFormat           string
	RecordingDirectory        string
	NotifyCommand             string
	EventSounds               bool
	SoundVolume               float32
	SpeakEvents               bool
	Timestamps                bool
	// The quality of what you send (gumbleutil.Quality): AudioQuality is
	// auto (or empty), highest, high, medium, low or custom; AudioBitrate
	// is the custom number of kilobits; SendMono sends one channel even
	// from a stereo microphone or file; AudioInterval is the packet length
	// in milliseconds, 10, 20, 40 or 60, or 0 for automatic. The same keys
	// as in Barnard's ~/.barnard.toml.
	AudioQuality  string `toml:",omitempty"`
	AudioBitrate  int    `toml:",omitempty"`
	SendMono      bool   `toml:",omitempty"`
	AudioInterval int    `toml:",omitempty"`
	// Monitor my audio: hear yourself as you are sent (off unless set),
	// at MonitorVolume (0 to 1). MonitorTipSaidFor is the output the
	// "headphones are best" tip was last said for ("default" for the
	// default one), so it is said once for each.
	MonitorAudio      bool
	MonitorVolume     float32
	MonitorTipSaidFor string `toml:",omitempty"`
	TalkKey           TalkKey
	Hotkeys           Hotkeys
	Servers           []*serverAudio
}

// Settings is the settings file and its contents. Read fields directly only
// on the window's own thread; other goroutines use Snapshot and Update.
type Settings struct {
	Data
	mu   sync.Mutex
	path string
	// saver, when set, keeps the settings somewhere else than
	// sona-chat.toml (see NewWithSaver).
	saver func(Data) error
}

// NewWithSaver makes settings that are kept by save instead of in a
// sona-chat.toml: Sona Chat's Linux engine keeps them in Barnard's own
// ~/.barnard.toml, which the Linux window and terminal Barnard share. save
// is called with the settings, under the lock, after every change.
func NewWithSaver(d Data, save func(Data) error) *Settings {
	if d.Hotkeys == (Hotkeys{}) {
		d.Hotkeys = DefaultHotkeys()
	}
	return &Settings{Data: d, saver: save}
}

// DefaultHotkeys are Sona's Barnard keys, the Windows way.
func DefaultHotkeys() Hotkeys {
	return Hotkeys{
		Talk:                   "Ctrl+T",
		VolumeDown:             "Left",
		VolumeUp:               "Right",
		VolumeReset:            "Backspace",
		MuteToggle:             "M",
		RecordToggle:           "Ctrl+R",
		Exit:                   "Ctrl+Q",
		ToggleTimestamps:       "F3",
		ClearOutput:            "Ctrl+L",
		HelpMenu:               "F1",
		NoiseSuppressionToggle: "F9",
		AGCToggle:              "F12",
		SelfMuteToggle:         "Alt+M",
		SelfDeafenToggle:       "Alt+D",
		PlayFile:               "Ctrl+O",
		StopFile:               "Ctrl+Shift+O",
		PrivateMessage:         "Ctrl+P",
		Status:                 "Ctrl+I",
		MonitorToggle:          "F8",
		MicTestToggle:          "Shift+F8",
		MonitorVolumeUp:        "Alt+Shift+Up",
		MonitorVolumeDown:      "Alt+Shift+Down",
	}
}

// SonaServer is the server Barnard for Windows starts with.
var SonaServer = SavedServer{Name: "Sona", Host: "sonalinux.com", Port: 64738}

// Defaults returns the first settings: those Sona ships for Barnard.
func Defaults() *Settings {
	return &Settings{Data: Data{
		Username:                  AccountName(),
		DefaultServer:             SonaServer.Address(),
		SavedServers:              []SavedServer{SonaServer},
		AudioDriver:               "",
		MicVolume:                 1.0,
		NoiseSuppressionEnabled:   false,
		AGCEnabled:                false,
		RememberTransmissionState: true,
		TransmissionActive:        true,
		RecordingFormat:           "wav",
		RecordingDirectory:        defaultRecordingDirectory(),
		EventSounds:               true,
		SoundVolume:               0.5,
		MonitorVolume:             1.0,
		SpeakEvents:               true,
		Timestamps:                false,
		TalkKey:                   TalkKey{Enabled: true, Key: "Ctrl+Alt+T", Hold: false},
		Hotkeys:                   DefaultHotkeys(),
	}}
}

// AccountName is the person's Windows account name, without the domain.
// Mumble names cannot have commas or slashes.
func AccountName() string {
	name := os.Getenv("USERNAME")
	if name == "" {
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
	}
	if i := strings.LastIndexAny(name, `\/`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		switch r {
		case ',', '/', '\\', '"':
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Sona Chat user"
	}
	return name
}

func defaultRecordingDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Sona Chat recordings"
	}
	return filepath.Join(home, "Music", "Sona Chat recordings")
}

// Dir is the folder of the settings file: %APPDATA%\Sona Chat on Windows.
func Dir() (string, error) {
	if dir := os.Getenv("SONA_CHAT_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Sona Chat"), nil
}

// DefaultPath is %APPDATA%\Sona Chat\sona-chat.toml.
func DefaultPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sona-chat.toml"), nil
}

// Load reads the settings file, or makes the first one. Settings missing
// from an older file get their first values; nothing the person set is
// changed.
func Load(path string) (*Settings, error) {
	s := Defaults()
	s.path = path
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, s.Save()
	}
	if err != nil {
		return nil, err
	}
	if err := toml.Unmarshal(data, &s.Data); err != nil {
		return nil, fmt.Errorf("the settings file %s has a mistake in it: %w", path, err)
	}
	s.fillMissing(data)
	return s, nil
}

// fillMissing gives settings that a file does not mention their first values.
func (s *Settings) fillMissing(data []byte) {
	var raw map[string]any
	_ = toml.Unmarshal(data, &raw)
	has := func(key string) bool { _, ok := raw[key]; return ok }
	d := Defaults()
	if !has("Username") || strings.TrimSpace(s.Username) == "" {
		s.Username = d.Username
	}
	if !has("SavedServers") {
		s.SavedServers = d.SavedServers
	}
	if !has("MicVolume") {
		s.MicVolume = d.MicVolume
	}
	if !has("RecordingFormat") {
		s.RecordingFormat = d.RecordingFormat
	}
	if !has("RecordingDirectory") {
		s.RecordingDirectory = d.RecordingDirectory
	}
	if !has("EventSounds") {
		s.EventSounds = d.EventSounds
	}
	if !has("SoundVolume") {
		s.SoundVolume = d.SoundVolume
	}
	if !has("MonitorVolume") {
		s.MonitorVolume = d.MonitorVolume
	}
	if !has("SpeakEvents") {
		s.SpeakEvents = d.SpeakEvents
	}
	if !has("RememberTransmissionState") {
		s.RememberTransmissionState = d.RememberTransmissionState
		s.TransmissionActive = d.TransmissionActive
	}
	if !has("TalkKey") {
		s.TalkKey = d.TalkKey
	}
	// Keys missing from the file keep Sona's keys.
	h, dh := &s.Hotkeys, d.Hotkeys
	fill := func(v *string, def string) {
		if strings.TrimSpace(*v) == "" {
			*v = def
		}
	}
	fill(&h.Talk, dh.Talk)
	fill(&h.VolumeDown, dh.VolumeDown)
	fill(&h.VolumeUp, dh.VolumeUp)
	fill(&h.VolumeReset, dh.VolumeReset)
	fill(&h.MuteToggle, dh.MuteToggle)
	fill(&h.RecordToggle, dh.RecordToggle)
	fill(&h.Exit, dh.Exit)
	fill(&h.ToggleTimestamps, dh.ToggleTimestamps)
	fill(&h.ClearOutput, dh.ClearOutput)
	fill(&h.HelpMenu, dh.HelpMenu)
	fill(&h.NoiseSuppressionToggle, dh.NoiseSuppressionToggle)
	fill(&h.AGCToggle, dh.AGCToggle)
	fill(&h.SelfMuteToggle, dh.SelfMuteToggle)
	fill(&h.SelfDeafenToggle, dh.SelfDeafenToggle)
	fill(&h.PlayFile, dh.PlayFile)
	fill(&h.StopFile, dh.StopFile)
	fill(&h.PrivateMessage, dh.PrivateMessage)
	fill(&h.Status, dh.Status)
	fill(&h.MonitorToggle, dh.MonitorToggle)
	fill(&h.MicTestToggle, dh.MicTestToggle)
	fill(&h.MonitorVolumeUp, dh.MonitorVolumeUp)
	fill(&h.MonitorVolumeDown, dh.MonitorVolumeDown)
}

// Path is where the settings are kept.
func (s *Settings) Path() string { return s.path }

// Save writes the settings file in one step (a new file, then a rename), so
// a crash cannot leave half a file.
func (s *Settings) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *Settings) saveLocked() error {
	if s.saver != nil {
		return s.saver(s.Data)
	}
	if s.path == "" {
		return errors.New("no settings file")
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return err
	}
	data, err := toml.Marshal(&s.Data)
	if err != nil {
		return err
	}
	header := []byte("# Sona Chat settings. Sona Chat writes this file when you change something\n" +
		"# in its window; you can also change it here while Sona Chat is closed.\n\n")
	file, err := os.CreateTemp(filepath.Dir(s.path), "sona-chat.toml.new-")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if _, err := file.Write(append(header, data...)); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Update changes settings under the lock and saves them.
func (s *Settings) Update(change func(*Settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s)
	return s.saveLocked()
}

// Snapshot returns a copy that can be read without the lock.
func (s *Settings) Snapshot() Data {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.Data
	c.SavedServers = append([]SavedServer(nil), s.SavedServers...)
	c.Servers = nil
	return c
}

func splitHostPort(address string) (string, int) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return strings.Trim(address, "[]"), 64738
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return host, 64738
	}
	return host, port
}

func (s *Settings) findUserLocked(address, username string) *userAudio {
	host, port := splitHostPort(address)
	var srv *serverAudio
	for _, candidate := range s.Servers {
		if candidate.Host == host && candidate.Port == port {
			srv = candidate
			break
		}
	}
	if srv == nil {
		srv = &serverAudio{Host: host, Port: port}
		s.Servers = append(s.Servers, srv)
	}
	for _, u := range srv.Users {
		if u.Username == username {
			return u
		}
	}
	u := &userAudio{Username: username, Boost: 1, Volume: 1}
	srv.Users = append(srv.Users, u)
	return u
}

// UserAudio is what is remembered about one person on one server.
type UserAudio struct {
	Boost        uint16
	Volume       float32
	LocallyMuted bool
}

// GetUserAudio returns the remembered volume and mute of a person.
func (s *Settings) GetUserAudio(address, username string) UserAudio {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findUserLocked(address, username)
	if u.Boost < 1 {
		u.Boost = 1
	}
	return UserAudio{Boost: u.Boost, Volume: u.Volume, LocallyMuted: u.LocallyMuted}
}

// SetUserAudio remembers the volume and mute of a person and saves.
func (s *Settings) SetUserAudio(address, username string, a UserAudio) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findUserLocked(address, username)
	u.Boost, u.Volume, u.LocallyMuted = a.Boost, a.Volume, a.LocallyMuted
	return s.saveLocked()
}

func (s *Settings) findServerLocked(address string) *serverAudio {
	host, port := splitHostPort(address)
	for _, candidate := range s.Servers {
		if candidate.Host == host && candidate.Port == port {
			return candidate
		}
	}
	srv := &serverAudio{Host: host, Port: port}
	s.Servers = append(s.Servers, srv)
	return srv
}

// GetTokens returns the channel passwords saved for a server.
func (s *Settings) GetTokens(address string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.findServerLocked(address).Tokens...)
}

// AddToken saves a channel password for a server, once.
func (s *Settings) AddToken(address, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	srv := s.findServerLocked(address)
	for _, t := range srv.Tokens {
		if t == token {
			return nil
		}
	}
	srv.Tokens = append(srv.Tokens, token)
	return s.saveLocked()
}

// SeedUserAudio and SeedToken fill in remembered volumes and channel
// passwords read from elsewhere (Barnard's settings), without saving.
func (s *Settings) SeedUserAudio(address, username string, a UserAudio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.findUserLocked(address, username)
	u.Boost, u.Volume, u.LocallyMuted = a.Boost, a.Volume, a.LocallyMuted
}

func (s *Settings) SeedToken(address, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	srv := s.findServerLocked(address)
	for _, t := range srv.Tokens {
		if t == token {
			return
		}
	}
	srv.Tokens = append(srv.Tokens, token)
}

// EachUserAudio and EachToken go through what is remembered, for a saver.
func (d Data) EachUserAudio(f func(address, username string, a UserAudio)) {
	for _, srv := range d.Servers {
		if srv == nil {
			continue
		}
		address := net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
		for _, u := range srv.Users {
			if u != nil {
				f(address, u.Username, UserAudio{Boost: u.Boost, Volume: u.Volume, LocallyMuted: u.LocallyMuted})
			}
		}
	}
}

func (d Data) EachToken(f func(address, token string)) {
	for _, srv := range d.Servers {
		if srv == nil {
			continue
		}
		address := net.JoinHostPort(srv.Host, strconv.Itoa(srv.Port))
		for _, t := range srv.Tokens {
			f(address, t)
		}
	}
}
