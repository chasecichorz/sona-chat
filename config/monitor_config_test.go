package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Monitor my audio is off, at full volume, until set; it is kept in
// Barnard's file and read again; at its first values it is left out.
func TestMonitorKeptInBarnardsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "barnard.toml")
	cfg := NewConfig(&path)
	if on, volume, tip := cfg.GetMonitor(); on || volume != 1 || tip != "" {
		t.Fatalf("first values: %v %v %q, want off, 1, no tip", on, volume, tip)
	}
	cfg.SetMonitor(true, 0.4, "default")
	if err := cfg.SaveConfig(); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"MonitorAudio = true", "MonitorVolume = 0.4", "MonitorTipSaidFor = 'default'"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("the file has no %q:\n%s", want, data)
		}
	}
	again := NewConfig(&path)
	if on, volume, tip := again.GetMonitor(); !on || volume != 0.4 || tip != "default" {
		t.Fatalf("read again: %v %v %q", on, volume, tip)
	}
	// Silent (0) is kept; off and full volume are the first values.
	again.SetMonitor(false, 0, "")
	if _, volume, _ := again.GetMonitor(); volume != 0 {
		t.Fatalf("volume 0 became %v", volume)
	}
	again.SetMonitor(false, 1, "")
	_ = again.SaveConfig()
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), "Monitor") {
		t.Fatalf("first values are left out of the file:\n%s", data)
	}
}
