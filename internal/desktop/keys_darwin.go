//go:build darwin

// SPDX-License-Identifier: GPL-2.0-only

package desktop

import "seam/internal/protocol"

// macOS Carbon/HIToolbox virtual keycodes mapped to Deskflow/X11 keysyms.
var macCodeToKey = map[uint16]uint16{
	0x00: 'a', 0x01: 's', 0x02: 'd', 0x03: 'f', 0x04: 'h', 0x05: 'g', 0x06: 'z', 0x07: 'x',
	0x08: 'c', 0x09: 'v', 0x0b: 'b', 0x0c: 'q', 0x0d: 'w', 0x0e: 'e', 0x0f: 'r',
	0x10: 'y', 0x11: 't', 0x12: '1', 0x13: '2', 0x14: '3', 0x15: '4', 0x16: '6', 0x17: '5',
	0x18: '=', 0x19: '9', 0x1a: '7', 0x1b: '-', 0x1c: '8', 0x1d: '0', 0x1e: ']', 0x1f: 'o',
	0x20: 'u', 0x21: '[', 0x22: 'i', 0x23: 'p', 0x24: 0xef0d, 0x25: 'l', 0x26: 'j', 0x27: '\'',
	0x28: 'k', 0x29: ';', 0x2a: '\\', 0x2b: ',', 0x2c: '/', 0x2d: 'n', 0x2e: 'm', 0x2f: '.',
	0x30: 0xef09, 0x31: ' ', 0x32: '`', 0x33: 0xef08, 0x35: 0xef1b,
	0x36: 0xefe8, 0x37: 0xefe7, 0x38: 0xefe1, 0x39: 0xefe5, 0x3a: 0xefe9, 0x3b: 0xefe3,
	0x3c: 0xefe2, 0x3d: 0xefea, 0x3e: 0xefe4,
	0x60: 0xefc2, 0x61: 0xefc3, 0x62: 0xefc4, 0x63: 0xefc0, 0x64: 0xefc5, 0x65: 0xefc6,
	0x67: 0xefc8, 0x6d: 0xefc7, 0x6f: protocol.KeyF12,
	0x72: 0xef63, 0x73: 0xef50, 0x74: 0xef55, 0x75: 0xefff, 0x76: 0xefc1,
	0x77: 0xef57, 0x78: 0xefbf, 0x79: 0xef56, 0x7a: 0xefbe,
	0x7b: 0xef51, 0x7c: 0xef53, 0x7d: 0xef54, 0x7e: 0xef52,
}

var keyToMacCode map[uint16]uint16

func init() {
	keyToMacCode = make(map[uint16]uint16, len(macCodeToKey)+26)
	for code, key := range macCodeToKey {
		if _, exists := keyToMacCode[key]; !exists {
			keyToMacCode[key] = code
		}
	}
	// Windows sends Super_L/R, not Meta_L/R. Command-Tab needs the
	// modifier's own release event to accept the selected application.
	keyToMacCode[0xefeb] = 0x37 // Left Win -> Left Command
	keyToMacCode[0xefec] = 0x36 // Right Win -> Right Command
	for ch := uint16('A'); ch <= 'Z'; ch++ {
		if code, ok := keyToMacCode[ch+32]; ok {
			keyToMacCode[ch] = code
		}
	}
	// Common shifted ASCII symbols on US ANSI layout
	shifted := map[uint16]uint16{
		'!': 0x12, '@': 0x13, '#': 0x14, '$': 0x15, '%': 0x17, '^': 0x16, '&': 0x1a, '*': 0x1c,
		'(': 0x19, ')': 0x1d, '_': 0x1b, '+': 0x18, '{': 0x21, '}': 0x1e, '|': 0x2a, ':': 0x29,
		'"': 0x27, '<': 0x2b, '>': 0x2f, '?': 0x2c, '~': 0x32,
	}
	for sym, code := range shifted {
		keyToMacCode[sym] = code
	}
}

func macFlagsToMods(flags uint64) uint16 {
	var mods uint16
	if flags&(1<<17) != 0 { // kCGEventFlagMaskShift
		mods |= protocol.Shift
	}
	if flags&(1<<18) != 0 { // kCGEventFlagMaskControl
		mods |= protocol.Control
	}
	if flags&(1<<19) != 0 { // kCGEventFlagMaskAlternate
		mods |= protocol.Alt
	}
	if flags&(1<<20) != 0 { // kCGEventFlagMaskCommand
		mods |= protocol.Super
	}
	return mods
}

func modsToMacFlags(mods uint16) uint64 {
	var flags uint64
	if mods&protocol.Shift != 0 {
		flags |= 1 << 17
	}
	if mods&protocol.Control != 0 {
		flags |= 1 << 18
	}
	if mods&protocol.Alt != 0 {
		flags |= 1 << 19
	}
	if mods&(protocol.Super|protocol.Meta) != 0 {
		flags |= 1 << 20
	}
	return flags
}
