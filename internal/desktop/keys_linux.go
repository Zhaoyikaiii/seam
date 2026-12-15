// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"deskflow-go/internal/protocol"

	"github.com/jezek/xgb/xproto"
)

func (d *xDesktop) loadKeys() error {
	setup := xproto.Setup(d.conn)
	mapping, err := xproto.GetKeyboardMapping(d.conn, setup.MinKeycode, byte(setup.MaxKeycode-setup.MinKeycode+1)).Reply()
	if err != nil {
		return err
	}
	d.first, d.stride, d.symbols = byte(setup.MinKeycode), int(mapping.KeysymsPerKeycode), mapping.Keysyms
	d.codes = make(map[uint16]byte, len(d.symbols))
	for level := 0; level < d.stride; level++ {
		for i := level; i < len(d.symbols); i += d.stride {
			if key := fromKeysym(d.symbols[i]); key != 0 && d.codes[key] == 0 {
				d.codes[key] = d.first + byte(i/d.stride)
			}
		}
	}
	return nil
}

func fromKeysym(symbol xproto.Keysym) uint16 {
	switch {
	case symbol >= 0x1008ff00 && symbol <= 0x1008ffff:
		return 0xe000 | uint16(symbol&0xff)
	case symbol >= 0xff00 && symbol <= 0xffff:
		return uint16(symbol) - 0x1000
	case symbol == 0xfe03:
		return 0xef7e
	case symbol >= 0x01000100 && symbol < 0x0100d800:
		return uint16(symbol)
	case symbol <= 0xff:
		return uint16(symbol)
	}
	return 0
}

func (d *xDesktop) keyID(code byte, state uint16) uint16 {
	start := (int(code) - int(d.first)) * d.stride
	if start < 0 || start >= len(d.symbols) {
		return 0
	}
	level := 0
	if d.stride > 1 {
		base := d.symbols[start]
		shift := state&xproto.KeyButMaskShift != 0
		num := state&xproto.KeyButMaskMod2 != 0
		switch {
		case base >= 0xff95 && base <= 0xff9f:
			if num != shift {
				level = 1
			}
		case base >= 'a' && base <= 'z' && state&xproto.KeyButMaskLock != 0:
			if !shift {
				level = 1
			}
		default:
			if shift {
				level = 1
			}
		}
		if state&xproto.KeyButMaskMod5 != 0 && d.stride > level+2 && d.symbols[start+level+2] != 0 {
			level += 2
		}
	}
	if symbol := d.symbols[start+level]; symbol != 0 {
		return fromKeysym(symbol)
	}
	return fromKeysym(d.symbols[start])
}

func xMods(state uint16) uint16 {
	var mask uint16
	if state&xproto.KeyButMaskShift != 0 {
		mask |= protocol.Shift
	}
	if state&xproto.KeyButMaskControl != 0 {
		mask |= protocol.Control
	}
	if state&xproto.KeyButMaskMod1 != 0 {
		mask |= protocol.Alt
	}
	if state&xproto.KeyButMaskMod4 != 0 {
		mask |= protocol.Super
	}
	if state&xproto.KeyButMaskMod5 != 0 {
		mask |= protocol.AltGr
	}
	return mask
}

func (d *xDesktop) injectKeyboard(e protocol.Event) {
	id := e.ID
	code := d.injected[id]
	if e.Kind == protocol.KeyDown {
		code = d.codes[e.Key]
		d.injected[id] = code
	}
	if code == 0 {
		return
	}
	switch e.Kind {
	case protocol.KeyDown:
		d.injectInput(xproto.KeyPress, code, 0, 0, 0)
	case protocol.KeyUp:
		d.injectInput(xproto.KeyRelease, code, 0, 0, 0)
		delete(d.injected, id)
	case protocol.KeyRepeat:
		for i := uint16(0); i < max(1, e.Count); i++ {
			d.injectInput(xproto.KeyRelease, code, 0, 0, 0)
			d.injectInput(xproto.KeyPress, code, 0, 0, 0)
		}
	}
}
