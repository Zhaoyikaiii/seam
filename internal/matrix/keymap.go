// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"runtime"
	"slices"
	"strings"
	"unicode"

	"seam/internal/desktop"
	"seam/internal/protocol"
)

const (
	BindModeLeader = "leader"
	BindModeChord  = "chord"

	ActionApplyPreset   = "apply_preset"
	ActionApplyLayout   = "apply_layout"
	ActionSetPointer    = "set_pointer"
	ActionSetKeyboard   = "set_keyboard"
	ActionSetAudio      = "set_audio"
	ActionCyclePointer  = "cycle_pointer"
	ActionCycleKeyboard = "cycle_keyboard"
	ActionCycleAudio    = "cycle_audio"
	ActionToggleAudio   = "toggle_audio"
	ActionReclaimAll    = "reclaim_all"
	ActionOpenPanel     = "open_panel"
)

type KeyBinding struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Mode     string `json:"mode"`     // "leader" or "chord"
	Sequence string `json:"sequence"` // e.g. "p w", "1" (leader) or "Ctrl+Alt+K" (chord)
	Action   string `json:"action"`   // Action*
	Target   string `json:"target"`   // preset ID or target device / "edge" / "follow" / "off"
	Source   string `json:"source"`   // optional source device / "any"
	Pinned   bool   `json:"pinned"`   // pin in Command Palette quick commands
}

type Keymap struct {
	Leader       string               `json:"leader"`
	TimeoutMs    int                  `json:"timeoutMs"`
	Bindings     []KeyBinding         `json:"bindings"`
	MacShortcuts desktop.MacShortcuts `json:"macShortcuts"`
}

type LeaderHint struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type LeaderState struct {
	Active bool         `json:"active"`
	Prefix string       `json:"prefix"`
	Hints  []LeaderHint `json:"hints"`
}

func (k Keymap) Clone() Keymap {
	k.Bindings = slices.Clone(k.Bindings)
	return k
}

func (k *Keymap) Clean() {
	k.MacShortcuts.Clean()
	k.Leader = NormalizeChord(k.Leader)
	if k.TimeoutMs <= 0 {
		k.TimeoutMs = 1500
	} else if k.TimeoutMs < 300 {
		k.TimeoutMs = 300
	} else if k.TimeoutMs > 5000 {
		k.TimeoutMs = 5000
	}
	if k.Bindings == nil {
		k.Bindings = []KeyBinding{}
	}
	for i := range k.Bindings {
		b := &k.Bindings[i]
		if b.Mode != BindModeChord {
			b.Mode = BindModeLeader
			b.Sequence = strings.Join(ParseSequence(b.Sequence), " ")
		} else {
			b.Sequence = NormalizeChord(b.Sequence)
		}
		b.Label = strings.TrimSpace(b.Label)
		b.Target = strings.TrimSpace(b.Target)
		b.Source = strings.TrimSpace(b.Source)
	}
}

// WithDefaults also accepts a settings file containing just macShortcuts.
func (k Keymap) WithDefaults(localName, remoteName string) Keymap {
	if (k.Leader == "" && len(k.Bindings) == 0) || IsLegacyDefaultKeymap(k) {
		shortcuts := k.MacShortcuts
		k = DefaultKeymap(localName, remoteName)
		k.MacShortcuts = shortcuts
	}
	k.Clean()
	return k
}

// DefaultPanelShortcut returns an OS-native default global panel summon chord:
// Cmd+Option+Space on macOS (Super+Alt+Space) and Ctrl+Alt+Space on Windows/Linux.
func DefaultPanelShortcut() string {
	if runtime.GOOS == "darwin" {
		return "Super+Alt+Space"
	}
	return "Ctrl+Alt+Space"
}

// DefaultLeader returns an OS-native default Leader chord:
// Cmd+Option+L on macOS (Super+Alt+L) and Ctrl+Alt+L on Windows/Linux.
func DefaultLeader() string {
	if runtime.GOOS == "darwin" {
		return "Super+Alt+L"
	}
	return "Ctrl+Alt+L"
}

// DefaultKeymap creates a minimal, focused Leader Key setup centered on
// choosing which pointer drives edge-crossing and where audio converges.
func DefaultKeymap(localName, remoteName string) Keymap {
	bindings := []KeyBinding{
		{ID: "ptr-any", Label: "指针 · 任意设备跨屏", Mode: BindModeLeader, Sequence: "m a", Action: ActionSetPointer, Source: RouteAny, Target: RouteEdge, Pinned: true},
	}
	if remoteName != "" {
		bindings = append(bindings, KeyBinding{ID: "ptr-remote", Label: "指针 · 使用 " + remoteName, Mode: BindModeLeader, Sequence: "m r", Action: ActionSetPointer, Source: remoteName, Target: RouteEdge, Pinned: true})
	}
	bindings = append(bindings,
		KeyBinding{ID: "ptr-local", Label: "指针 · 使用本机", Mode: BindModeLeader, Sequence: "m l", Action: ActionSetPointer, Source: localName, Target: RouteEdge, Pinned: true},
		KeyBinding{ID: "aud-local", Label: "声音 · 汇聚到本机", Mode: BindModeLeader, Sequence: "a l", Action: ActionSetAudio, Target: localName, Pinned: true},
	)
	if remoteName != "" {
		bindings = append(bindings, KeyBinding{ID: "aud-remote", Label: "声音 · 汇聚到 " + remoteName, Mode: BindModeLeader, Sequence: "a r", Action: ActionSetAudio, Target: remoteName, Pinned: true})
	}
	bindings = append(bindings, KeyBinding{ID: "aud-toggle", Label: "声音 · 开关汇聚", Mode: BindModeLeader, Sequence: "a t", Action: ActionToggleAudio, Pinned: true})
	km := Keymap{
		Leader:    DefaultLeader(),
		TimeoutMs: 1500,
		Bindings:  bindings,
	}
	km.Clean()
	return km
}

// IsLegacyDefaultKeymap detects the older verbose 15-binding auto-generated keymap.
func IsLegacyDefaultKeymap(km Keymap) bool {
	if len(km.Bindings) != 15 {
		return false
	}
	return km.Bindings[0].ID == "b-preset-1" && km.Bindings[len(km.Bindings)-1].ID == "b-chord-aud"
}

var namedKeyToCode = map[string]uint16{
	"space":     ' ',
	"enter":     0xef0d,
	"return":    0xef0d,
	"tab":       0xef09,
	"esc":       0xef1b,
	"escape":    0xef1b,
	"backspace": 0xef08,
	"delete":    0xefff,
	"insert":    0xef63,
	"home":      0xef50,
	"end":       0xef57,
	"pageup":    0xef55,
	"pagedown":  0xef56,
	"left":      0xef51,
	"up":        0xef52,
	"right":     0xef53,
	"down":      0xef54,
	"f1":        0xefbe,
	"f2":        0xefbf,
	"f3":        0xefc0,
	"f4":        0xefc1,
	"f5":        0xefc2,
	"f6":        0xefc3,
	"f7":        0xefc4,
	"f8":        0xefc5,
	"f9":        0xefc6,
	"f10":       0xefc7,
	"f11":       0xefc8,
	"f12":       protocol.KeyF12,
}

var codeToNamedKey map[uint16]string

func init() {
	codeToNamedKey = make(map[uint16]string, len(namedKeyToCode))
	for name, code := range namedKeyToCode {
		if name == "return" || name == "escape" {
			continue
		}
		codeToNamedKey[code] = name
	}
}

func isModifierKey(key uint16) bool {
	return key >= 0xefe1 && key <= 0xefee
}

// EventToToken converts a protocol.KeyDown event's key into a canonical lowercase token (e.g. "k", "1", "space", "f12").
func EventToToken(key uint16) string {
	if isModifierKey(key) || key == 0 {
		return ""
	}
	if name, ok := codeToNamedKey[key]; ok {
		return name
	}
	if key >= 33 && key <= 126 {
		return strings.ToLower(string(rune(key)))
	}
	return ""
}

// ParseSequence splits a Leader sequence like "p w", "1", or "pm" into canonical lowercase tokens.
func ParseSequence(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Fields(raw)
	var out []string
	for _, part := range parts {
		lower := strings.ToLower(strings.TrimSpace(part))
		if lower == "" {
			continue
		}
		if _, ok := namedKeyToCode[lower]; ok || len([]rune(lower)) == 1 {
			out = append(out, lower)
			continue
		}
		// Allow compact multi-character sequences like "pm" -> ["p", "m"].
		for _, r := range lower {
			if !unicode.IsSpace(r) {
				out = append(out, string(r))
			}
		}
	}
	return out
}

type parsedChord struct {
	mods  uint16
	token string
	valid bool
}

func parseChord(raw string) parsedChord {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return parsedChord{}
	}
	var mods uint16
	var keyTok string
	for _, part := range strings.Split(raw, "+") {
		p := strings.ToLower(strings.TrimSpace(part))
		switch p {
		case "":
			continue
		case "ctrl", "control":
			mods |= protocol.Control
		case "alt", "option", "opt":
			mods |= protocol.Alt
		case "shift":
			mods |= protocol.Shift
		case "super", "meta", "cmd", "command", "win":
			mods |= protocol.Super
		case "cmdorctrl", "mod":
			if runtime.GOOS == "darwin" {
				mods |= protocol.Super
			} else {
				mods |= protocol.Control
			}
		default:
			keyTok = p
		}
	}
	if keyTok == "" {
		return parsedChord{}
	}
	if keyTok == "return" {
		keyTok = "enter"
	} else if keyTok == "escape" {
		keyTok = "esc"
	}
	return parsedChord{mods: mods, token: keyTok, valid: true}
}

func formatTokenDisplay(tok string) string {
	switch tok {
	case "space":
		return "Space"
	case "enter":
		return "Enter"
	case "tab":
		return "Tab"
	case "esc":
		return "Esc"
	case "backspace":
		return "Backspace"
	case "delete":
		return "Delete"
	case "up":
		return "Up"
	case "down":
		return "Down"
	case "left":
		return "Left"
	case "right":
		return "Right"
	case "home":
		return "Home"
	case "end":
		return "End"
	case "pageup":
		return "PageUp"
	case "pagedown":
		return "PageDown"
	}
	if strings.HasPrefix(tok, "f") && len(tok) >= 2 && len(tok) <= 3 {
		return strings.ToUpper(tok)
	}
	if len(tok) == 1 {
		return strings.ToUpper(tok)
	}
	return tok
}

// NormalizeChord formats a hotkey string canonically, e.g. "alt+ctrl+l" -> "Ctrl+Alt+L".
func NormalizeChord(raw string) string {
	c := parseChord(raw)
	if !c.valid {
		return ""
	}
	var parts []string
	if c.mods&protocol.Control != 0 {
		parts = append(parts, "Ctrl")
	}
	if c.mods&protocol.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if c.mods&protocol.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if c.mods&protocol.Super != 0 {
		parts = append(parts, "Super")
	}
	parts = append(parts, formatTokenDisplay(c.token))
	return strings.Join(parts, "+")
}

// MatchChord checks whether a KeyDown event matches a chord string like "Ctrl+Alt+L" or "Alt+Space".
func MatchChord(raw string, e protocol.Event) bool {
	c := parseChord(raw)
	if !c.valid {
		return false
	}
	tok := EventToToken(e.Key)
	if tok == "" || tok != c.token {
		return false
	}
	// Normalize event modifiers to Control|Alt|Shift|Super.
	evMods := e.Mods & (protocol.Control | protocol.Alt | protocol.Shift | protocol.Super)
	return evMods == c.mods
}

// MatchLeaderSequence checks exact and prefix matches for a Leader sequence.
func (k Keymap) MatchLeaderSequence(tokens []string) (exact *KeyBinding, hasPrefix bool) {
	if len(tokens) == 0 {
		return nil, false
	}
	for i := range k.Bindings {
		b := &k.Bindings[i]
		if b.Mode != BindModeLeader {
			continue
		}
		seq := ParseSequence(b.Sequence)
		if len(seq) == 0 || len(seq) < len(tokens) {
			continue
		}
		match := true
		for j := range tokens {
			if seq[j] != tokens[j] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if len(seq) == len(tokens) && exact == nil {
			exact = b
		} else if len(seq) > len(tokens) {
			hasPrefix = true
		}
	}
	return exact, hasPrefix
}

// LeaderHints returns the available next-key hints for a given Leader prefix (which-key style).
func (k Keymap) LeaderHints(prefix []string) []LeaderHint {
	seen := make(map[string]struct{})
	var hints []LeaderHint
	for _, b := range k.Bindings {
		if b.Mode != BindModeLeader {
			continue
		}
		seq := ParseSequence(b.Sequence)
		if len(seq) <= len(prefix) {
			continue
		}
		ok := true
		for i := range prefix {
			if seq[i] != prefix[i] {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		nextKey := seq[len(prefix)]
		if _, dup := seen[nextKey]; dup {
			continue
		}
		seen[nextKey] = struct{}{}
		label := b.Label
		if len(seq) > len(prefix)+1 {
			label = "+更多"
		}
		hints = append(hints, LeaderHint{Key: formatTokenDisplay(nextKey), Label: label})
	}
	return hints
}
