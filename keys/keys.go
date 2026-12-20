// Package keys reads and writes key names such as "Ctrl+T", "Alt+M",
// "Left" or "Ctrl+Alt+T", the way barnard.toml stores them, as Windows
// virtual key codes and modifiers.
package keys

import (
	"fmt"
	"strings"
)

// Modifiers.
const (
	Ctrl = 1 << iota
	Alt
	Shift
	Win
)

// Key is one key with its modifiers.
type Key struct {
	VK   uint16
	Mods int
}

var names = map[string]uint16{
	"backspace": 0x08, "tab": 0x09, "enter": 0x0D, "return": 0x0D, "pause": 0x13,
	"capslock": 0x14, "caps lock": 0x14, "escape": 0x1B, "esc": 0x1B, "space": 0x20,
	"pageup": 0x21, "page up": 0x21, "pgup": 0x21, "pagedown": 0x22, "page down": 0x22, "pgdn": 0x22,
	"end": 0x23, "home": 0x24, "left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"insert": 0x2D, "delete": 0x2E, "del": 0x2E,
	"applications": 0x5D, "apps": 0x5D,
	"numpad0": 0x60, "numpad1": 0x61, "numpad2": 0x62, "numpad3": 0x63, "numpad4": 0x64,
	"numpad5": 0x65, "numpad6": 0x66, "numpad7": 0x67, "numpad8": 0x68, "numpad9": 0x69,
	"multiply": 0x6A, "add": 0x6B, "subtract": 0x6D, "decimal": 0x6E, "divide": 0x6F,
	"numlock": 0x90, "num lock": 0x90, "scrolllock": 0x91, "scroll lock": 0x91,
	"semicolon": 0xBA, "plus": 0xBB, "comma": 0xBC, "minus": 0xBD, "period": 0xBE,
	"slash": 0xBF, "grave": 0xC0, "leftbracket": 0xDB, "backslash": 0xDC,
	"rightbracket": 0xDD, "quote": 0xDE,
}

var display = map[uint16]string{
	0x08: "Backspace", 0x09: "Tab", 0x0D: "Enter", 0x13: "Pause", 0x14: "Caps Lock",
	0x1B: "Escape", 0x20: "Space", 0x21: "Page Up", 0x22: "Page Down", 0x23: "End",
	0x24: "Home", 0x25: "Left", 0x26: "Up", 0x27: "Right", 0x28: "Down",
	0x2D: "Insert", 0x2E: "Delete", 0x5D: "Applications", 0x90: "Num Lock", 0x91: "Scroll Lock",
	0x6A: "Multiply", 0x6B: "Add", 0x6D: "Subtract", 0x6E: "Decimal", 0x6F: "Divide",
	0xBA: "Semicolon", 0xBB: "Plus", 0xBC: "Comma", 0xBD: "Minus", 0xBE: "Period",
	0xBF: "Slash", 0xC0: "Grave", 0xDB: "LeftBracket", 0xDC: "Backslash",
	0xDD: "RightBracket", 0xDE: "Quote",
}

// Parse reads a key name. Barnard's terminal names ("ctrl_t", "alt_m",
// "arrow_left", "f1") are understood too, so Sona's keys carry over.
func Parse(s string) (Key, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Key{}, fmt.Errorf("no key")
	}
	lower := strings.ToLower(s)
	// Barnard's terminal style: ctrl_t, alt_m, arrow_left.
	if !strings.Contains(lower, "+") && strings.Contains(lower, "_") {
		lower = strings.ReplaceAll(lower, "arrow_", "")
		lower = strings.ReplaceAll(lower, "_", "+")
	}
	parts := strings.Split(lower, "+")
	var k Key
	for i, p := range parts {
		p = strings.TrimSpace(p)
		last := i == len(parts)-1
		switch {
		case !last && (p == "ctrl" || p == "control"):
			k.Mods |= Ctrl
		case !last && (p == "alt"):
			k.Mods |= Alt
		case !last && p == "shift":
			k.Mods |= Shift
		case !last && (p == "win" || p == "windows"):
			k.Mods |= Win
		case !last:
			return Key{}, fmt.Errorf("%q: %q is not Ctrl, Alt, Shift or Win", s, p)
		default:
			vk, ok := vkOf(p)
			if !ok {
				return Key{}, fmt.Errorf("%q: unknown key %q", s, p)
			}
			k.VK = vk
		}
	}
	if k.VK == 0 {
		return Key{}, fmt.Errorf("%q has no key", s)
	}
	return k, nil
}

func vkOf(p string) (uint16, bool) {
	if vk, ok := names[p]; ok {
		return vk, true
	}
	if len(p) == 1 {
		c := p[0]
		switch {
		case c >= 'a' && c <= 'z':
			return uint16(c - 'a' + 'A'), true
		case c >= '0' && c <= '9':
			return uint16(c), true
		}
	}
	if len(p) >= 2 && p[0] == 'f' {
		n := 0
		for _, c := range p[1:] {
			if c < '0' || c > '9' {
				return 0, false
			}
			n = n*10 + int(c-'0')
		}
		if n >= 1 && n <= 24 {
			return uint16(0x70 + n - 1), true
		}
	}
	return 0, false
}

// String writes a key the way Parse reads it and people say it.
func (k Key) String() string {
	var parts []string
	if k.Mods&Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if k.Mods&Alt != 0 {
		parts = append(parts, "Alt")
	}
	if k.Mods&Shift != 0 {
		parts = append(parts, "Shift")
	}
	if k.Mods&Win != 0 {
		parts = append(parts, "Win")
	}
	parts = append(parts, KeyName(k.VK))
	return strings.Join(parts, "+")
}

// KeyName is the name of a key without modifiers.
func KeyName(vk uint16) string {
	if name, ok := display[vk]; ok {
		return name
	}
	switch {
	case vk >= 'A' && vk <= 'Z', vk >= '0' && vk <= '9':
		return string(rune(vk))
	case vk >= 0x70 && vk <= 0x87:
		return fmt.Sprintf("F%d", vk-0x70+1)
	case vk >= 0x60 && vk <= 0x69:
		return fmt.Sprintf("Numpad%d", vk-0x60)
	}
	return fmt.Sprintf("Key%d", vk)
}
