// SPDX-License-Identifier: GPL-2.0-only

package protocol

import "fmt"

type Point struct{ X, Y int }

type Rect struct{ X, Y, W, H int }

func (r Rect) Valid() bool {
	return r.W > 0 && r.H > 0 && r.W <= 32767 && r.H <= 32767 &&
		r.X >= -32768 && r.Y >= -32768 && r.X <= 32768-r.W && r.Y <= 32768-r.H
}
func (r Rect) Center() Point { return Point{r.X + r.W/2, r.Y + r.H/2} }
func (r Rect) Clamp(p Point) Point {
	return Point{min(max(p.X, r.X), r.X+r.W-1), min(max(p.Y, r.Y), r.Y+r.H-1)}
}
func (r Rect) Contains(p Point) bool { return r.Clamp(p) == p }

type Kind uint8

const (
	Move Kind = iota + 1
	Relative
	KeyDown
	KeyUp
	KeyRepeat
	ButtonDown
	ButtonUp
	Wheel
	Enter
	Leave
	Reset
	Check
	Gesture
)

// Raw multi-touch gesture IDs emitted by local touchpad capture backends.
const (
	GestureSwipeUp3    uint16 = 1
	GestureSwipeDown3  uint16 = 2
	GestureSwipeLeft3  uint16 = 3
	GestureSwipeRight3 uint16 = 4
	GestureSwipeUp4    uint16 = 5
	GestureSwipeDown4  uint16 = 6
	GestureSwipeLeft4  uint16 = 7
	GestureSwipeRight4 uint16 = 8
)

// Semantic gesture action IDs injected into target OS backends.
const (
	GestureActionNone           uint16 = 0
	GestureActionMissionControl uint16 = 100
	GestureActionShowDesktop    uint16 = 101
	GestureActionAppExpose      uint16 = 102
	GestureActionSwitchApp      uint16 = 103
	GestureActionSpacePrev      uint16 = 104
	GestureActionSpaceNext      uint16 = 105
)

const (
	Shift = 1 << iota
	Control
	Alt
	Meta
	Super
	AltGr
)

const KeyF12 = 0xefc9

type Event struct {
	Kind Kind
	Point
	Key, ID, Mods, Count uint16
	Seq                  uint32
	// Held is set by the capture backend when an input on the local desktop
	// must be released there before focus can move to a peer.
	Held bool
	// Local is set by the capture backend when an event is observed while the
	// channel is not actively captured (e.g. for global hotkey inspection).
	Local bool
}

func AppendEvent(dst []byte, e Event, minor uint16) []byte {
	var b [12]byte
	switch e.Kind {
	case Move, Relative, Wheel:
		BE.PutUint16(b[:], uint16(e.X))
		BE.PutUint16(b[2:], uint16(e.Y))
		code := "DMMV"
		if e.Kind == Relative {
			code = "DMRM"
		} else if e.Kind == Wheel {
			code = "DMWM"
		}
		return Frame(dst, code, b[:4])
	case ButtonDown, ButtonUp:
		b[0] = byte(e.ID)
		code := "DMDN"
		if e.Kind == ButtonUp {
			code = "DMUP"
		}
		return Frame(dst, code, b[:1])
	case KeyDown, KeyUp, KeyRepeat:
		BE.PutUint16(b[:], e.Key)
		BE.PutUint16(b[2:], e.Mods)
		code, size := "DKDN", 6
		switch e.Kind {
		case KeyUp:
			code = "DKUP"
			BE.PutUint16(b[4:], e.ID)
		case KeyDown:
			BE.PutUint16(b[4:], e.ID)
			if minor >= 8 {
				code, size = "DKDL", 10 // empty language tag
			}
		case KeyRepeat:
			code, size = "DKRP", 8
			BE.PutUint16(b[4:], e.Count)
			BE.PutUint16(b[6:], e.ID)
			if minor >= 8 {
				size = 12
			}
		}
		return Frame(dst, code, b[:size])
	case Enter:
		BE.PutUint16(b[:], uint16(e.X))
		BE.PutUint16(b[2:], uint16(e.Y))
		BE.PutUint32(b[4:], e.Seq)
		BE.PutUint16(b[8:], e.Mods)
		return Frame(dst, "CINN", b[:10])
	case Leave:
		return Frame(dst, "COUT", nil)
	case Gesture:
		BE.PutUint16(b[:], e.Key)
		BE.PutUint16(b[2:], e.Mods)
		return Frame(dst, "DMGS", b[:4])
	}
	return dst
}

func ParseEvent(code string, b []byte, minor uint16) (Event, bool, error) {
	bad := func() (Event, bool, error) {
		return Event{}, true, ErrPacket
	}
	switch code {
	case "DMMV", "DMRM", "DMWM":
		if len(b) != 4 {
			return bad()
		}
		kind := Move
		if code == "DMRM" {
			kind = Relative
		} else if code == "DMWM" {
			kind = Wheel
		}
		return Event{Kind: kind, Point: Point{Signed(b), Signed(b[2:])}}, true, nil
	case "DMDN", "DMUP":
		if len(b) != 1 || b[0] == 0 {
			return bad()
		}
		kind := ButtonDown
		if code == "DMUP" {
			kind = ButtonUp
		}
		return Event{Kind: kind, ID: uint16(b[0])}, true, nil
	case "DKDN", "DKDL", "DKUP", "DKRP":
		kind, size, button := KeyDown, 6, 4
		tag := code == "DKDL" || (code == "DKRP" && minor >= 8)
		if code == "DKUP" {
			kind = KeyUp
		} else if code == "DKRP" {
			kind, size, button = KeyRepeat, 8, 6
		}
		if (!tag && len(b) != size) || (tag && (len(b) < size+4 || BE.Uint32(b[size:]) != uint32(len(b)-size-4))) {
			return bad()
		}
		e := Event{Kind: kind, Key: BE.Uint16(b), Mods: BE.Uint16(b[2:]), ID: BE.Uint16(b[button:])}
		if kind == KeyRepeat {
			e.Count = BE.Uint16(b[4:])
		}
		return e, true, nil
	case "CINN":
		if len(b) != 10 {
			return bad()
		}
		return Event{Kind: Enter, Point: Point{Signed(b), Signed(b[2:])}, Seq: BE.Uint32(b[4:]), Mods: BE.Uint16(b[8:])}, true, nil
	case "COUT":
		if len(b) != 0 {
			return bad()
		}
		return Event{Kind: Leave}, true, nil
	case "DMGS":
		if len(b) != 4 {
			return bad()
		}
		return Event{Kind: Gesture, Key: BE.Uint16(b), Mods: BE.Uint16(b[2:])}, true, nil
	}
	return Event{}, false, nil
}

func ScreenInfo(r Rect, p Point) []byte {
	var b [14]byte
	for i, v := range [...]int{r.X, r.Y, r.W, r.H, 0, p.X, p.Y} {
		BE.PutUint16(b[i*2:], uint16(v))
	}
	return b[:]
}

func ParseScreenInfo(b []byte) (Rect, error) {
	if len(b) == 14 {
		r := Rect{Signed(b), Signed(b[2:]), Signed(b[4:]), Signed(b[6:])}
		if r.Valid() {
			return r, nil
		}
	}
	return Rect{}, fmt.Errorf("%w: invalid screen geometry", ErrPacket)
}
