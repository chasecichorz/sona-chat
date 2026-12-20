package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.stormux.org/storm/barnard/gumble/gumble"
	"git.stormux.org/storm/barnard/uiterm"
)

// Regression: an explicit -config path silently fell back to in-memory
// defaults, then overwrote the intended file on exit.
func TestRequireConfigFileRejectsMissingExplicitPath(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.toml")
	if err := RequireConfigFile(missing); err == nil {
		t.Fatal("missing explicit config was accepted")
	}
}

func TestRequireConfigFileRejectsNonRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.fifo")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err := RequireConfigFile(path); err == nil {
		t.Fatal("directory was accepted as an explicit config file")
	}
}

func TestConfigBackfillsRecordingDefaults(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "barnard.toml")
	if err := os.WriteFile(configPath, []byte("[hotkeys]\ntalk = \"f1\"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := NewConfig(&configPath)

	if got := cfg.GetRecordingFormat(); got != "flac" {
		t.Fatalf("expected default recording format flac, got %q", got)
	}
	if got := cfg.GetRecordingDirectory(); got != filepath.Join(os.Getenv("HOME"), "Audio") {
		t.Fatalf("expected default recording directory ~/Audio, got %q", got)
	}
	if cfg.GetHotkeys().RecordToggle == nil {
		t.Fatal("expected record toggle hotkey to be backfilled")
	}
	if got := *cfg.GetHotkeys().RecordToggle; got != uiterm.KeyCtrlR {
		t.Fatalf("expected record toggle ctrl_r, got %s", got)
	}
	if got := cfg.GetHotkeys().SelfDeafenToggle; got == nil || *got != uiterm.KeyAltD {
		t.Fatalf("expected self deafen toggle alt_d, got %v", got)
	}
	if cfg.GetHotkeys().AdminMenu == nil {
		t.Fatal("expected admin menu hotkey to be backfilled")
	}
	if got := *cfg.GetHotkeys().AdminMenu; got != uiterm.KeyF10 {
		t.Fatalf("expected admin menu f10, got %s", got)
	}
	if cfg.GetHotkeys().HelpMenu != nil {
		t.Fatalf("help binding collided with the configured F1 talk key: %v", *cfg.GetHotkeys().HelpMenu)
	}
	for name, got := range map[string]*uiterm.Key{
		"clear output":     cfg.GetHotkeys().ClearOutput,
		"scroll to top":    cfg.GetHotkeys().ScrollToTop,
		"scroll to bottom": cfg.GetHotkeys().ScrollToBottom,
	} {
		if got == nil {
			t.Fatalf("expected %s hotkey to be backfilled", name)
		}
	}
	if got := *cfg.GetHotkeys().ClearOutput; got != uiterm.KeyCtrlL {
		t.Fatalf("expected clear output ctrl_l, got %s", got)
	}
	if got := *cfg.GetHotkeys().ScrollToTop; got != uiterm.KeyHome {
		t.Fatalf("expected scroll to top home, got %s", got)
	}
	if got := *cfg.GetHotkeys().ScrollToBottom; got != uiterm.KeyEnd {
		t.Fatalf("expected scroll to bottom end, got %s", got)
	}
}

func TestNewHotkeyDefaults(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "barnard.toml")
	cfg := NewConfig(&configPath)
	if err := cfg.SaveConfig(); err != nil {
		t.Fatal(err)
	}
	hotkeys := NewConfig(&configPath).GetHotkeys()
	tests := []struct {
		name string
		got  *uiterm.Key
		want uiterm.Key
	}{
		{name: "talk", got: hotkeys.Talk, want: uiterm.KeyCtrlT},
		{name: "volume down", got: hotkeys.VolumeDown, want: uiterm.KeyArrowLeft},
		{name: "volume up", got: hotkeys.VolumeUp, want: uiterm.KeyArrowRight},
		{name: "volume reset", got: hotkeys.VolumeReset, want: uiterm.KeyBackspace},
		{name: "tree mute", got: hotkeys.MuteToggle, want: uiterm.KeyM},
		{name: "self mute", got: hotkeys.SelfMuteToggle, want: uiterm.KeyAltM},
		{name: "self deafen", got: hotkeys.SelfDeafenToggle, want: uiterm.KeyAltD},
		{name: "actions menu", got: hotkeys.AdminMenu, want: uiterm.KeyF10},
		{name: "keyboard help", got: hotkeys.HelpMenu, want: uiterm.KeyF1},
		{name: "exit", got: hotkeys.Exit, want: uiterm.KeyCtrlQ},
	}
	for _, tt := range tests {
		if tt.got == nil || *tt.got != tt.want {
			t.Errorf("%s default = %v, want %s", tt.name, tt.got, tt.want)
		}
	}
}

func TestExplicitLegacyHotkeysRemainConfigured(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "barnard.toml")
	data := []byte("[hotkeys]\ntalk = \"f1\"\nvolumedown = \"f5\"\nvolumeup = \"f6\"\nvolumereset = \"f8\"\nmutetoggle = \"f7\"\nadminmenu = \"f11\"\nexit = \"f10\"\n")
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatal(err)
	}

	hotkeys := NewConfig(&configPath).GetHotkeys()
	if *hotkeys.Talk != uiterm.KeyF1 || *hotkeys.VolumeDown != uiterm.KeyF5 ||
		*hotkeys.VolumeUp != uiterm.KeyF6 || *hotkeys.VolumeReset != uiterm.KeyF8 ||
		*hotkeys.MuteToggle != uiterm.KeyF7 || *hotkeys.AdminMenu != uiterm.KeyF11 ||
		*hotkeys.Exit != uiterm.KeyF10 {
		t.Fatalf("explicit legacy hotkeys were replaced: %+v", hotkeys)
	}
	if hotkeys.HelpMenu != nil {
		t.Fatalf("F1 help collided with explicit legacy F1 transmit binding: %v", *hotkeys.HelpMenu)
	}
}

func TestResetUserAudioRestoresAndPersistsDefaults(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "barnard.toml")
	cfg := NewConfig(&configPath)
	user := &gumble.User{Name: "Username"}
	user.SetBoost(4)
	user.SetVolume(0.4)
	user.SetLocallyMuted(true)

	if err := cfg.ResetUserAudio("example.test:64738", []*gumble.User{user}); err != nil {
		t.Fatal(err)
	}
	if user.Boost() != 1 || user.Volume() != 1.0 || user.LocallyMuted() {
		t.Fatalf("runtime audio was not reset: boost=%d volume=%v muted=%v", user.Boost(), user.Volume(), user.LocallyMuted())
	}
	storedUser := cfg.findUser("example.test:64738", user.Name)
	if storedUser.Boost != 1 || storedUser.Volume != 1.0 || storedUser.LocallyMuted {
		t.Fatalf("saved audio was not reset: %+v", storedUser)
	}
}

func TestAGCDefaultsOnAndPersists(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "barnard.toml")
	if err := os.WriteFile(configPath, []byte("[hotkeys]\ntalk = \"f1\"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	cfg := NewConfig(&configPath)
	if !cfg.GetAGCEnabled() {
		t.Fatal("expected AGC to default to enabled")
	}
	if cfg.GetHotkeys().AGCToggle == nil {
		t.Fatal("expected AGC toggle hotkey to be backfilled")
	}
	if got := *cfg.GetHotkeys().AGCToggle; got != uiterm.KeyF12 {
		t.Fatalf("expected AGC toggle f12, got %s", got)
	}

	if err := cfg.SetAGCEnabled(false); err != nil {
		t.Fatal(err)
	}
	reloaded := NewConfig(&configPath)
	if reloaded.GetAGCEnabled() {
		t.Fatal("expected disabled AGC setting to persist")
	}
	if got := *reloaded.GetHotkeys().AGCToggle; got != uiterm.KeyF12 {
		t.Fatalf("expected saved AGC toggle to reload as f12, got %s", got)
	}
}

func TestRememberTransmissionStateDefaultsOffAndPersists(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "barnard.toml")
	cfg := NewConfig(&configPath)
	if cfg.GetRememberTransmissionState() {
		t.Fatal("expected transmission-state remembering to default off")
	}
	if cfg.GetTransmissionActive() {
		t.Fatal("expected remembered transmission state to default off")
	}

	if err := cfg.SetRememberTransmissionState(true, false); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetTransmissionActive(true); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "RememberTransmissionState = true") ||
		!strings.Contains(string(saved), "TransmissionActive = true") {
		t.Fatalf("saved TOML does not contain the transmission settings:\n%s", saved)
	}
	reloaded := NewConfig(&configPath)
	if !reloaded.GetRememberTransmissionState() || !reloaded.GetTransmissionActive() {
		t.Fatal("expected enabled transmission-state remembering and active state to persist")
	}

	if err := reloaded.SetRememberTransmissionState(false, true); err != nil {
		t.Fatal(err)
	}
	reloaded = NewConfig(&configPath)
	if reloaded.GetRememberTransmissionState() || reloaded.GetTransmissionActive() {
		t.Fatal("expected disabling transmission-state remembering to clear the saved state")
	}
}

// Regression: malformed and IPv6 addresses were split at every colon and
// could panic while merely reading a saved user preference.
func TestMakeHostPortHandlesIPv6AndMalformedAddress(t *testing.T) {
	host, port := makeHostPort("[2001:db8::1]:64739")
	if host != "2001:db8::1" || port != 64739 {
		t.Fatalf("got %q:%d", host, port)
	}
	host, port = makeHostPort("not-a-host-port")
	if host != "not-a-host-port" || port != 64738 {
		t.Fatalf("got %q:%d", host, port)
	}
}

// Regression: a stored zero mic volume was treated as an uninitialized value,
// so a persisted mute became full volume after reconnecting.
func TestMicVolumeAllowsPersistedMute(t *testing.T) {
	path := filepath.Join(t.TempDir(), "barnard.toml")
	cfg := NewConfig(&path)
	cfg.SetMicVolume(0)
	if got := cfg.GetMicVolume(); got != 0 {
		t.Fatalf("got %v, want mute", got)
	}
}

func TestConfigUsesHomeEnvironmentForDefaultPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	configPath := "~/.barnard.toml"

	cfg := NewConfig(&configPath)
	cfg.SaveConfig()

	if _, err := os.Stat(filepath.Join(dir, ".barnard.toml")); err != nil {
		t.Fatalf("expected config to be written under HOME: %v", err)
	}
}
