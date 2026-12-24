package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"git.stormux.org/storm/barnard/settings"
)

// TestMain: these tests run outside the private world of tests/private.sh,
// so OpenAL is given its null driver: no test can reach a real microphone
// or speaker.
func TestMain(m *testing.M) {
	os.Setenv("ALSOFT_DRIVERS", "null")
	os.Exit(m.Run())
}

type lines struct{ got []string }

func (l *lines) Line(text string, speak bool) {
	if speak {
		l.got = append(l.got, text)
	}
}
func (l *lines) Changed() {}

func newTestCore(t *testing.T, d settings.Data) (*Core, *lines, *[]settings.Data) {
	t.Helper()
	saved := &[]settings.Data{}
	s := settings.NewWithSaver(d, func(d settings.Data) error {
		*saved = append(*saved, d)
		return nil
	})
	ui := &lines{}
	return New(s, ui, Options{}), ui, saved
}

// The switch says "on" and "off", is kept, and the headphones tip is said
// once for each output that may be speakers.
func TestMonitorSaysOnAndOffAndTheTipOnce(t *testing.T) {
	c, ui, saved := newTestCore(t, settings.Data{MonitorVolume: 1})
	defer c.Close()
	if c.Monitoring() {
		t.Fatal("Monitor my audio must be off at first")
	}
	c.ToggleMonitor()
	if !c.Monitoring() || len(ui.got) != 1 || !strings.HasPrefix(ui.got[0], "Monitor my audio on") ||
		!strings.Contains(ui.got[0], "Headphones are best") {
		t.Fatalf("on: said %q", ui.got)
	}
	last := (*saved)[len(*saved)-1]
	if !last.MonitorAudio || last.MonitorTipSaidFor != "default" {
		t.Fatalf("not kept: %+v", last)
	}
	c.ToggleMonitor()
	c.ToggleMonitor()
	if len(ui.got) != 3 || ui.got[1] != "Monitor my audio off" || ui.got[2] != "Monitor my audio on" {
		t.Fatalf("off and on again (no tip the second time): said %q", ui.got)
	}
	// Another output: the tip once more. Headphones: none.
	_ = c.S.Update(func(s *settings.Settings) { s.OutputDevice = "Speakers (Realtek)" })
	c.SetMonitor(true)
	if !strings.Contains(ui.got[3], "Headphones are best") {
		t.Fatalf("a new output gets the tip: %q", ui.got[3])
	}
	_ = c.S.Update(func(s *settings.Settings) { s.OutputDevice = "Headset Earphone (Arctis 7)" })
	c.SetMonitor(true)
	if strings.Contains(ui.got[4], "Headphones") {
		t.Fatalf("a headset gets no tip: %q", ui.got[4])
	}
}

func TestMonitorVolume(t *testing.T) {
	c, ui, saved := newTestCore(t, settings.Data{MonitorVolume: 1})
	defer c.Close()
	if v := c.ChangeMonitorVolume(-0.1); v != 0.9 || ui.got[0] != "Monitor volume 90 percent" {
		t.Fatalf("quieter: %v, said %q", v, ui.got)
	}
	if v := c.ChangeMonitorVolume(0.5); v != 1 {
		t.Fatalf("never above 100 percent: %v", v)
	}
	if v := c.SetMonitorVolume(-3); v != 0 {
		t.Fatalf("never below 0: %v", v)
	}
	if last := (*saved)[len(*saved)-1]; last.MonitorVolume != 0 {
		t.Fatalf("not kept: %+v", last)
	}
}

// Test my microphone needs a microphone; without one it says so and is
// off. (The sound itself is checked by tests/monitor-test.sh.)
func TestMicTestWithoutAMicrophone(t *testing.T) {
	c, ui, _ := newTestCore(t, settings.Data{MonitorVolume: 1})
	defer c.Close()
	c.SetMicTest(true)
	if c.MicTesting() || len(ui.got) == 0 || !strings.HasPrefix(ui.got[len(ui.got)-1], "Test my microphone: ") {
		t.Fatalf("without a microphone: testing %v, said %q", c.MicTesting(), ui.got)
	}
	c.SetMicTest(false)
	if ui.got[len(ui.got)-1] != "Test my microphone is off" {
		t.Fatalf("off when it was not on: %q", ui.got)
	}
}

// Windows: an old settings file gets the monitor's first values; the keys
// are filled in.
func TestWindowsSettingsFillTheMonitor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sona-chat.toml")
	if err := os.WriteFile(path, []byte("Username = 'Kim'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := settings.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.MonitorAudio || s.MonitorVolume != 1 {
		t.Fatalf("first values: %v %v", s.MonitorAudio, s.MonitorVolume)
	}
	h := s.Hotkeys
	if h.MonitorToggle != "F8" || h.MicTestToggle != "Shift+F8" || h.MonitorVolumeUp != "Alt+Shift+Up" || h.MonitorVolumeDown != "Alt+Shift+Down" {
		t.Fatalf("keys: %+v", h)
	}
	_ = s.Update(func(s *settings.Settings) { s.MonitorVolume = 0; s.MonitorAudio = true })
	again, err := settings.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.MonitorAudio || again.MonitorVolume != 0 {
		t.Fatalf("a silent monitor (0) must stay 0: %v %v", again.MonitorAudio, again.MonitorVolume)
	}
}
