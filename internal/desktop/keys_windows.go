// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"unicode"
	"unsafe"

	"deskflow-go/internal/protocol"
)

var windowsKeys = map[uint32]uint16{
	0x20: ' ',
	0x08: 0xef08, 0x09: 0xef09, 0x0c: 0xef0b, 0x0d: 0xef0d, 0x13: 0xef13, 0x14: 0xefe5, 0x1b: 0xef1b,
	0x21: 0xef55, 0x22: 0xef56, 0x23: 0xef57, 0x24: 0xef50, 0x25: 0xef51, 0x26: 0xef52, 0x27: 0xef53, 0x28: 0xef54,
	0x2c: 0xef61, 0x2d: 0xef63, 0x2e: 0xefff, 0x5b: 0xefeb, 0x5c: 0xefec, 0x5d: 0xef67,
	0x6a: 0xefaa, 0x6b: 0xefab, 0x6c: 0xefac, 0x6d: 0xefad, 0x6e: 0xefae, 0x6f: 0xefaf,
	0x90: 0xef7f, 0x91: 0xef14, 0xa0: 0xefe1, 0xa1: 0xefe2, 0xa2: 0xefe3, 0xa3: 0xefe4, 0xa4: 0xefe9, 0xa5: 0xefea,
	0xad: 0xe0ad, 0xae: 0xe0ae, 0xaf: 0xe0af, 0xb0: 0xe0b0, 0xb1: 0xe0b1, 0xb2: 0xe0b2, 0xb3: 0xe0b3,
}

var deskflowKeys = func() map[uint16]uint16 {
	keys := make(map[uint16]uint16, len(windowsKeys)+18)
	for vk, dk := range windowsKeys {
		keys[dk] = uint16(vk)
	}
	keys[0xefe7], keys[0xefe8], keys[0xef7e] = 0xa4, 0xa5, 0xa5
	keys[0xef8d] = 0x0d
	for i, vk := range [...]uint16{0x24, 0x25, 0x26, 0x27, 0x28, 0x21, 0x22, 0x23, 0x0c, 0x2d, 0x2e} {
		keys[0xef95+uint16(i)] = vk
	}
	return keys
}()

func foregroundLayout() uintptr {
	window, _, _ := getForegroundWindow.Call()
	thread, _, _ := getWindowThread.Call(window, 0)
	layout, _, _ := getKeyboardLayout.Call(thread)
	return layout
}

func winKeyID(vk, scan, flags uint32, mods uint16) uint16 {
	if vk == 0x0d && flags&1 != 0 {
		return 0xef8d
	}
	if vk >= 0x70 && vk <= 0x87 {
		return 0xefbe + uint16(vk-0x70)
	}
	if vk >= 0x60 && vk <= 0x69 {
		return 0xefb0 + uint16(vk-0x60)
	}
	if flags&1 == 0 {
		switch vk {
		case 0x24:
			return 0xef95
		case 0x25:
			return 0xef96
		case 0x26:
			return 0xef97
		case 0x27:
			return 0xef98
		case 0x28:
			return 0xef99
		case 0x21:
			return 0xef9a
		case 0x22:
			return 0xef9b
		case 0x23:
			return 0xef9c
		case 0x0c:
			return 0xef9d
		case 0x2d:
			return 0xef9e
		case 0x2e:
			return 0xef9f
		}
	}
	if k := windowsKeys[vk]; k != 0 {
		return k
	}
	var state [256]byte
	var output [8]uint16
	if mods&protocol.Shift != 0 {
		state[0x10] = 0x80
	}
	caps, _, _ := getKeyState.Call(0x14)
	state[0x14] = byte(caps & 1)
	if mods&(protocol.Control|protocol.Alt) == protocol.Control|protocol.Alt {
		state[0x11], state[0x12] = 0x80, 0x80
	}
	n, _, _ := toUnicode.Call(uintptr(vk), uintptr(scan), uintptr(unsafe.Pointer(&state[0])),
		uintptr(unsafe.Pointer(&output[0])), uintptr(len(output)), 4, foregroundLayout())
	if int32(n) == 1 && output[0] >= 32 {
		return output[0]
	}
	if vk >= 'A' && vk <= 'Z' {
		if mods&protocol.Shift == 0 {
			return uint16(vk + 'a' - 'A')
		}
		return uint16(vk)
	}
	return 0
}

func makeKeyboard(e protocol.Event) (keyboardInput, bool) {
	vk, flags := deskflowKeys[e.Key], uint32(0)
	if e.Key >= 0xefbe && e.Key <= 0xefd5 {
		vk = 0x70 + e.Key - 0xefbe
	} else if e.Key >= 0xefb0 && e.Key <= 0xefb9 {
		vk = 0x60 + e.Key - 0xefb0
	}
	if e.Key == 0xef8d || vk == 0xa3 || vk == 0xa5 || vk == 0x6f ||
		vk == 0x5b || vk == 0x5c || vk == 0x5d ||
		(vk >= 0x21 && vk <= 0x2e && (e.Key < 0xef95 || e.Key > 0xef9f)) {
		flags |= 1
	}
	var scan uint16
	if vk == 0 {
		r := rune(e.Key)
		if r >= 0xe000 || !unicode.IsPrint(r) {
			return keyboardInput{}, false
		}
		mapped, _, _ := vkKeyScan.Call(uintptr(e.Key), foregroundLayout())
		needed := (uint16(mapped) >> 8) & 7
		if uint16(mapped) != 0xffff && (needed == e.Mods&7 || e.Mods&(protocol.Control|protocol.Alt|protocol.Super|protocol.Meta) != 0 || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')) {
			vk = uint16(mapped) & 0xff
		} else {
			flags |= 4
			scan = e.Key
		}
	}
	return keyboardInput{vk: vk, scan: scan, flags: flags, extra: inputMark}, true
}

func (d *winDesktop) injectKey(e protocol.Event) error {
	k, ok := d.sentKeys[e.ID]
	if e.Kind == protocol.KeyDown && !ok {
		k, ok = makeKeyboard(e)
	}
	if !ok {
		return nil
	}
	if e.Kind == protocol.KeyUp {
		k.flags |= 2
	}
	one := winInput{kind: 1}
	*(*keyboardInput)(unsafe.Pointer(&one.mouse)) = k
	count := uint16(1)
	if e.Kind == protocol.KeyRepeat {
		count = max(1, e.Count)
	}
	for i := uint16(0); i < count; i++ {
		if err := submitInput(&one); err != nil {
			return err
		}
	}
	if e.Kind == protocol.KeyDown {
		d.sentKeys[e.ID] = k
	} else if e.Kind == protocol.KeyUp {
		delete(d.sentKeys, e.ID)
	}
	return nil
}
