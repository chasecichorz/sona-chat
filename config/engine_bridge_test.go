package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Linux engine keeps volumes, channel passwords and its switches in
// Barnard's file, and Barnard reads them back as its own.
func TestEngineBridgeRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "barnard.toml")
	if err := os.WriteFile(path, []byte("NotifyCommand = ''\n\n[Hotkeys]\nTalk = 'ctrl_t'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := NewConfig(&path)
	cfg.SetUserAudio("example.org:64738", "Ann", 2, 1, true)
	cfg.SetToken("example.org:64738", "secret")
	cfg.SetToken("example.org:64738", "secret")
	cfg.SetAudioState(0.7, true, false, true, true)
	if err := cfg.SaveConfig(); err != nil {
		t.Fatal(err)
	}
	again := NewConfig(&path)
	users := again.AllUserAudio()
	if len(users) != 1 || users[0].Username != "Ann" || users[0].Boost != 2 || !users[0].LocallyMuted ||
		users[0].Host != "example.org" || users[0].Port != 64738 {
		t.Fatalf("users = %+v", users)
	}
	if tokens := again.AllTokens()["example.org:64738"]; len(tokens) != 1 || tokens[0] != "secret" {
		t.Fatalf("tokens = %v", tokens)
	}
	if again.GetMicVolume() != 0.7 || !again.GetNoiseSuppressionEnabled() || again.GetAGCEnabled() ||
		!again.GetRememberTransmissionState() || !again.GetTransmissionActive() {
		t.Fatal("the switches did not come back")
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "Talk = 'ctrl_t'") || !strings.Contains(string(data), "NotifyCommand = ''") {
		t.Fatalf("Barnard's own settings changed:\n%s", data)
	}
}

// Remember off never leaves "transmitting" saved.
func TestEngineBridgeRememberOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "barnard.toml")
	cfg := NewConfig(&path)
	cfg.SetAudioState(1, false, true, false, true)
	if cfg.GetTransmissionActive() {
		t.Fatal("transmission state kept with remember off")
	}
}
