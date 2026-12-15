// SPDX-License-Identifier: GPL-2.0-only

package desktop

import "seam/internal/protocol"

// MacShortcuts belongs to the physical keyboard's computer. It applies
// only while that keyboard is controlling macOS.
type MacShortcuts struct {
	Enabled bool   `json:"enabled"`
	WinTap  string `json:"winTap"`
}

const (
	WinTapStageManager   = "stage_manager"
	WinTapMissionControl = "mission_control"
	WinTapNone           = "none"
)

func (c *MacShortcuts) Clean() {
	switch c.WinTap {
	case "":
		c.WinTap = WinTapStageManager
	case WinTapStageManager, WinTapMissionControl, WinTapNone:
	default:
		c.WinTap = WinTapNone
	}
}

// Virtual key IDs are outside the range of Windows VKs and Mac keycodes.
// The peer tracks key-up and disconnect cleanup by ID, not by symbol.
const (
	switchCommandID = 0xfffe
	tapActionID     = 0xfffd
	keyTab          = 0xef09
	keyLeftWin      = 0xefeb
	keyRightWin     = 0xefec
	keyLeftCommand  = 0xefe7
	keyRightCommand = 0xefe8
)

type MacShortcutState struct {
	tapKey    uint16
	switching bool
	redo      bool
}

// CancelTap also covers mouse actions and chords consumed by Seam itself.
func (s *MacShortcutState) CancelTap() { s.tapKey = 0 }

func switchCommand(kind protocol.Kind, mods uint16) protocol.Event {
	return protocol.Event{Kind: kind, Key: keyLeftWin, ID: switchCommandID, Mods: mods, Count: 1}
}

// Reset releases a synthetic Command when the physical Option key will
// no longer be observed locally. Remote peers release all keys on Leave.
func (s *MacShortcutState) Reset(emit func(protocol.Event)) {
	if s.switching {
		emit(switchCommand(protocol.KeyUp, 0))
	}
	*s = MacShortcutState{}
}

// Map emits events in order. Only change the modifiers on recognized
// shortcuts, leaving Ctrl+Tab, Ctrl+Space, AltGr and plain Option intact.
func (s *MacShortcutState) Map(e protocol.Event, cfg MacShortcuts, emit func(protocol.Event)) {
	if !cfg.Enabled {
		emit(e)
		return
	}
	if s.switching && e.Mods&protocol.Alt == 0 {
		s.switching = false
		emit(switchCommand(protocol.KeyUp, e.Mods))
	}
	if e.Kind == protocol.KeyDown && e.Key == keyTab && e.Mods&^protocol.Shift == protocol.Alt && !s.switching {
		s.switching = true
		emit(switchCommand(protocol.KeyDown, e.Mods&^protocol.Alt|protocol.Super))
	}
	if s.switching {
		e.Mods = e.Mods&^protocol.Alt | protocol.Super
		emit(e)
		return
	}

	switch e.Key {
	case keyLeftWin, keyRightWin, keyLeftCommand, keyRightCommand:
		emit(e) // Keep normal Command chords, including Win+Tab.
		if e.Kind == protocol.KeyDown && e.Mods == protocol.Super && s.tapKey == 0 {
			s.tapKey = e.Key
		} else {
			tap := e.Kind == protocol.KeyUp && e.Mods == 0 && s.tapKey == e.Key
			s.CancelTap()
			if tap {
				emitWinTap(cfg.WinTap, emit)
			}
		}
		return
	}
	s.CancelTap()
	key := e.Key
	if key >= 'A' && key <= 'Z' {
		key += 'a' - 'A'
	}
	if key == 'y' && e.Kind == protocol.KeyDown {
		s.redo = e.Mods == protocol.Control
	}
	if key == 'y' && s.redo {
		e.Key = 'z'
		if e.Mods&protocol.Control != 0 {
			e.Mods = protocol.Super | protocol.Shift
		}
		s.redo = e.Kind != protocol.KeyUp
	} else if e.Mods&^protocol.Shift == protocol.Control {
		switch key {
		case 'a', 'b', 'c', 'd', 'f', 'g', 'i', 'k', 'l', 'n', 'o', 'p', 'r', 's', 't', 'u', 'v', 'w', 'x', 'z',
			'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '=', '+', '-':
			e.Mods = e.Mods&^protocol.Control | protocol.Super
		case 0xef51, 0xef53, 0xef08, 0xefff: // move/delete one word
			e.Mods = e.Mods&^protocol.Control | protocol.Alt
		}
	}
	emit(e)
}

func emitWinTap(action string, emit func(protocol.Event)) {
	e := protocol.Event{Kind: protocol.KeyDown, ID: tapActionID, Count: 1}
	switch action {
	case WinTapStageManager:
		// Assign this chord to Turn Stage Manager On/Off in System Settings.
		e.Key, e.Mods = 's', protocol.Control|protocol.Alt|protocol.Super
	case WinTapMissionControl:
		e.Key, e.Mods = 0xef52, protocol.Control // Control + Up
	default:
		return
	}
	emit(e)
	e.Kind, e.Mods = protocol.KeyUp, 0
	emit(e)
}
