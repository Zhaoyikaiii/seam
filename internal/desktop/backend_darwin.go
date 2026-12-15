//go:build darwin

// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"seam/internal/protocol"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	darwinInputMark = 0x4466476f

	cgEventLeftMouseDown      = 1
	cgEventLeftMouseUp        = 2
	cgEventRightMouseDown     = 3
	cgEventRightMouseUp       = 4
	cgEventMouseMoved         = 5
	cgEventLeftMouseDragged   = 6
	cgEventRightMouseDragged  = 7
	cgEventKeyDown            = 10
	cgEventKeyUp              = 11
	cgEventFlagsChanged       = 12
	cgEventScrollWheel        = 22
	cgEventOtherMouseDown     = 25
	cgEventOtherMouseUp       = 26
	cgEventOtherMouseDragged  = 27
	cgEventTapDisabledTimeout = 0xFFFFFFFE

	cgFieldMouseClickState   = 1
	cgFieldMouseButtonNumber = 3
	cgFieldMouseDeltaX       = 4
	cgFieldMouseDeltaY       = 5
	cgFieldKeyboardKeycode   = 9
	cgFieldScrollDeltaAxis1  = 11
	cgFieldScrollDeltaAxis2  = 12
	cgFieldSourceUserData    = 42
)

type cgPoint struct{ X, Y float64 }
type cgSize struct{ W, H float64 }
type cgRect struct {
	Origin cgPoint
	Size   cgSize
}

var (
	darwinOnce sync.Once
	darwinErr  error

	axIsProcessTrusted            func() bool
	cgMainDisplayID               func() uint32
	cgDisplayBounds               func(uint32) cgRect
	cgWarpMouseCursorPosition     func(cgPoint) int32
	cgAssociateMouseCursor        func(uint32) int32
	cgDisplayHideCursor           func(uint32) int32
	cgDisplayShowCursor           func(uint32) int32
	cgEventTapCreate              func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	cgEventTapEnable              func(uintptr, bool)
	cgEventTapPostEvent           func(uintptr, uintptr)
	cgEventCreate                 func(uintptr) uintptr
	cgEventGetIntegerValueField   func(uintptr, uint32) int64
	cgEventSetIntegerValueField   func(uintptr, uint32, int64)
	cgEventGetLocation            func(uintptr) cgPoint
	cgEventGetFlags               func(uintptr) uint64
	cgEventSetFlags               func(uintptr, uint64)
	cgEventCreateMouseEvent       func(uintptr, uint32, cgPoint, uint32) uintptr
	cgEventCreateKeyboardEvent    func(uintptr, uint16, bool) uintptr
	cgEventCreateScrollWheelEvent func(uintptr, uint32, uint32, int32, int32, int32) uintptr
	cgEventPost                   func(uint32, uintptr)
	cfMachPortCreateRunLoopSource func(uintptr, uintptr, int64) uintptr
	cfMachPortInvalidate          func(uintptr)
	cfRunLoopGetCurrent           func() uintptr
	cfRunLoopAddSource            func(uintptr, uintptr, uintptr)
	cfRunLoopRunInMode            func(uintptr, float64, bool) int32
	cfRelease                     func(uintptr)
	cfRunLoopCommonModes          uintptr
	cfRunLoopDefaultMode          uintptr
)

func loadDarwinFrameworks() error {
	darwinOnce.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
		if err != nil {
			darwinErr = fmt.Errorf("load CoreGraphics: %w", err)
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
		if err != nil {
			darwinErr = fmt.Errorf("load CoreFoundation: %w", err)
			return
		}
		as, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY)
		if err != nil {
			darwinErr = fmt.Errorf("load ApplicationServices: %w", err)
			return
		}
		purego.RegisterLibFunc(&axIsProcessTrusted, as, "AXIsProcessTrusted")
		purego.RegisterLibFunc(&cgMainDisplayID, cg, "CGMainDisplayID")
		purego.RegisterLibFunc(&cgDisplayBounds, cg, "CGDisplayBounds")
		purego.RegisterLibFunc(&cgWarpMouseCursorPosition, cg, "CGWarpMouseCursorPosition")
		purego.RegisterLibFunc(&cgAssociateMouseCursor, cg, "CGAssociateMouseAndMouseCursorPosition")
		purego.RegisterLibFunc(&cgDisplayHideCursor, cg, "CGDisplayHideCursor")
		purego.RegisterLibFunc(&cgDisplayShowCursor, cg, "CGDisplayShowCursor")
		purego.RegisterLibFunc(&cgEventTapCreate, cg, "CGEventTapCreate")
		purego.RegisterLibFunc(&cgEventTapEnable, cg, "CGEventTapEnable")
		purego.RegisterLibFunc(&cgEventTapPostEvent, cg, "CGEventTapPostEvent")
		purego.RegisterLibFunc(&cgEventCreate, cg, "CGEventCreate")
		purego.RegisterLibFunc(&cgEventGetIntegerValueField, cg, "CGEventGetIntegerValueField")
		purego.RegisterLibFunc(&cgEventSetIntegerValueField, cg, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&cgEventGetLocation, cg, "CGEventGetLocation")
		purego.RegisterLibFunc(&cgEventGetFlags, cg, "CGEventGetFlags")
		purego.RegisterLibFunc(&cgEventSetFlags, cg, "CGEventSetFlags")
		purego.RegisterLibFunc(&cgEventCreateMouseEvent, cg, "CGEventCreateMouseEvent")
		purego.RegisterLibFunc(&cgEventCreateKeyboardEvent, cg, "CGEventCreateKeyboardEvent")
		// Use the non-variadic API so both axes use the correct arm64 ABI.
		purego.RegisterLibFunc(&cgEventCreateScrollWheelEvent, cg, "CGEventCreateScrollWheelEvent2")
		purego.RegisterLibFunc(&cgEventPost, cg, "CGEventPost")
		purego.RegisterLibFunc(&cfMachPortCreateRunLoopSource, cf, "CFMachPortCreateRunLoopSource")
		purego.RegisterLibFunc(&cfMachPortInvalidate, cf, "CFMachPortInvalidate")
		purego.RegisterLibFunc(&cfRunLoopGetCurrent, cf, "CFRunLoopGetCurrent")
		purego.RegisterLibFunc(&cfRunLoopAddSource, cf, "CFRunLoopAddSource")
		purego.RegisterLibFunc(&cfRunLoopRunInMode, cf, "CFRunLoopRunInMode")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
		sym, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
		if err != nil {
			darwinErr = fmt.Errorf("resolve kCFRunLoopCommonModes: %w", err)
			return
		}
		cfRunLoopCommonModes = *(*uintptr)(unsafe.Add(unsafe.Pointer(nil), sym))
		sym, err = purego.Dlsym(cf, "kCFRunLoopDefaultMode")
		if err != nil {
			darwinErr = fmt.Errorf("resolve kCFRunLoopDefaultMode: %w", err)
			return
		}
		cfRunLoopDefaultMode = *(*uintptr)(unsafe.Add(unsafe.Pointer(nil), sym))
	})
	return darwinErr
}

type darwinDesktop struct {
	rect protocol.Rect
	mu   sync.Mutex

	handle                          func(protocol.Event) Decision
	capturePointer, captureKeyboard bool
	anchor                          cgPoint
	clicks                          macClickSequence
	injectedButtons                 uint32 // bit per Quartz mouse button, guarded by mu
	dragPos                         protocol.Point
	cursorHidden, cursorDetached    bool
	observePointer                  bool
	leaderPending                   bool
	macShortcuts                    MacShortcuts
	macKeys                         MacShortcutState
	tap                             uintptr
	swipeTap                        uintptr
	captureSwipes, swiping          bool
	revoked                         atomic.Bool
}

var currentDarwin atomic.Pointer[darwinDesktop]

var darwinTapCallback = purego.NewCallback(func(proxy uintptr, eventType uint32, event uintptr, refcon uintptr) uintptr {
	d := currentDarwin.Load()
	if d == nil {
		return event
	}
	if eventType == cgEventTapDisabledTimeout {
		if d.tap != 0 {
			cgEventTapEnable(d.tap, true)
		}
		return event
	}
	if d.handleTap(proxy, eventType, event) {
		return 0 // swallow event
	}
	return event
})

func Open(_ bool) (Desktop, error) {
	if err := loadDarwinFrameworks(); err != nil {
		return nil, err
	}
	if !axIsProcessTrusted() {
		return nil, ErrAccessibility
	}
	bounds := cgDisplayBounds(cgMainDisplayID())
	rect := protocol.Rect{
		X: int(bounds.Origin.X),
		Y: int(bounds.Origin.Y),
		W: int(bounds.Size.W),
		H: int(bounds.Size.H),
	}
	if !rect.Valid() {
		return nil, fmt.Errorf("unsupported macOS display bounds: %+v", rect)
	}
	return &darwinDesktop{
		rect: rect,
	}, nil
}

func (d *darwinDesktop) Bounds() protocol.Rect { return d.rect }
func (d *darwinDesktop) Close()                {}

func (d *darwinDesktop) PointerPosition() (protocol.Point, bool) {
	ev := cgEventCreate(0)
	if ev == 0 {
		return protocol.Point{}, false
	}
	defer cfRelease(ev)
	p := cgEventGetLocation(ev)
	return protocol.Point{X: int(p.X), Y: int(p.Y)}, true
}

func (d *darwinDesktop) Wake() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.handle != nil {
		d.decide(protocol.Event{Kind: protocol.Check})
	}
}

func (d *darwinDesktop) Capture(ctx context.Context, handle func(protocol.Event) Decision) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if !currentDarwin.CompareAndSwap(nil, d) {
		return errors.New("a macOS capture backend is already running in this process")
	}
	defer currentDarwin.Store(nil)

	var mask uint64
	for _, t := range []uint32{
		cgEventLeftMouseDown, cgEventLeftMouseUp,
		cgEventRightMouseDown, cgEventRightMouseUp,
		cgEventMouseMoved, cgEventLeftMouseDragged, cgEventRightMouseDragged,
		cgEventKeyDown, cgEventKeyUp, cgEventFlagsChanged,
		cgEventScrollWheel,
		cgEventOtherMouseDown, cgEventOtherMouseUp, cgEventOtherMouseDragged,
	} {
		mask |= 1 << t
	}

	// Intercept trackpad motion before it moves the session cursor when
	// the system permits a HID tap. Keep the session tap as a fallback.
	tap := cgEventTapCreate(0, 0, 0, mask, darwinTapCallback, 0)
	if tap == 0 {
		tap = cgEventTapCreate(1, 0, 0, mask, darwinTapCallback, 0)
	}
	if tap == 0 {
		if !axIsProcessTrusted() {
			return ErrAccessibility
		}
		return errors.New("无法创建 macOS 事件拦截器（请确认已授予辅助功能与输入监控权限）")
	}
	d.tap = tap
	defer func() {
		cgEventTapEnable(tap, false)
		cfMachPortInvalidate(tap)
		cfRelease(tap)
		d.tap = 0
	}()

	source := cfMachPortCreateRunLoopSource(0, tap, 0)
	if source == 0 {
		return errors.New("failed to create CFRunLoopSource for event tap")
	}
	defer cfRelease(source)

	loop := cfRunLoopGetCurrent()

	cfRunLoopAddSource(loop, source, cfRunLoopCommonModes)
	cgEventTapEnable(tap, true)

	d.mu.Lock()
	d.handle = handle
	d.decide(protocol.Event{Kind: protocol.Check})
	d.mu.Unlock()
	tp := openDarwinTouchpad(func(gesture uint16) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.handle != nil {
			d.decide(protocol.Event{Kind: protocol.Gesture, Key: gesture, Local: true})
		}
	})
	defer tp.close()
	if tp != nil {
		stopSwipeTap := d.installSwipeTap(loop)
		defer stopSwipeTap()
	}

	return d.runCaptureLoop(ctx)
}

func (d *darwinDesktop) runCaptureLoop(ctx context.Context) error {
	// Revoking Accessibility can leave both event taps enabled even when
	// posting events no longer works. Check trust even if the user is idle.
	const timedOut = 3 // kCFRunLoopRunTimedOut
	for ctx.Err() == nil {
		result := cfRunLoopRunInMode(cfRunLoopDefaultMode, 0.5, false)
		if !axIsProcessTrusted() {
			d.revoked.Store(true)
			break
		}
		if result != timedOut {
			break
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	// Reset changes the user's saved routes. Permission loss must only
	// relinquish local control and terminate the affected connections.
	if !d.revoked.Load() && (d.capturePointer || d.captureKeyboard) {
		d.decide(protocol.Event{Kind: protocol.Reset})
	}
	d.handle = nil
	d.resetMacKeys()
	d.setPointerCapture(false)
	d.captureKeyboard, d.captureSwipes, d.swiping = false, false, false
	d.injectedButtons = 0
	if d.revoked.Load() {
		return ErrAccessibility
	}
	return nil
}

// Called with d.mu held. CoreGraphics counts hide/show calls, so transition
// only once per crossing and release our own hide on disconnect or shutdown.
func (d *darwinDesktop) setPointerCapture(active bool) {
	if d.capturePointer == active {
		return
	}
	d.capturePointer = active
	d.clicks = macClickSequence{}
	d.injectedButtons = 0
	if active {
		pos, ok := d.PointerPosition()
		if !ok {
			pos = d.rect.Center()
		}
		d.anchor = cgPoint{X: float64(pos.X), Y: float64(pos.Y)}
		d.cursorHidden = cgDisplayHideCursor(0) == 0
		d.cursorDetached = cgAssociateMouseCursor(0) == 0
		return
	}
	if d.cursorDetached {
		cgAssociateMouseCursor(1)
		d.cursorDetached = false
	}
	if d.cursorHidden {
		cgDisplayShowCursor(0)
		d.cursorHidden = false
	}
}

func (d *darwinDesktop) decide(e protocol.Event) Decision {
	decision := d.handle(e)
	if d.observePointer && !decision.ObservePointer {
		d.clicks = macClickSequence{}
	}
	d.setPointerCapture(decision.PointerActive())
	d.captureSwipes = decision.CaptureSwipes
	if !d.captureSwipes {
		d.swiping = false
	}
	d.observePointer = decision.ObservePointer
	if d.macShortcuts != decision.MacShortcuts || d.captureKeyboard != decision.KeyboardActive() {
		d.resetMacKeys()
		d.macShortcuts = decision.MacShortcuts
	}
	d.captureKeyboard = decision.KeyboardActive()
	d.leaderPending = decision.LeaderPending
	if decision.Warp {
		pt := cgPoint{X: float64(decision.Point.X), Y: float64(decision.Point.Y)}
		cgWarpMouseCursorPosition(pt)
	}
	return decision
}

func (d *darwinDesktop) resetMacKeys() {
	d.macKeys.Reset(func(e protocol.Event) { _ = d.Inject(e) })
}

func (d *darwinDesktop) handleTap(proxy uintptr, eventType uint32, event uintptr) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if cgEventGetIntegerValueField(event, cgFieldSourceUserData) == darwinInputMark {
		// Suppress late motion after a crossing, but always let button-up through.
		switch eventType {
		case cgEventMouseMoved, cgEventLeftMouseDragged, cgEventRightMouseDragged, cgEventOtherMouseDragged:
			return d.capturePointer
		}
		return false
	}
	switch eventType {
	case cgEventKeyDown, cgEventLeftMouseDown, cgEventRightMouseDown, cgEventOtherMouseDown, cgEventScrollWheel:
		d.macKeys.CancelTap()
	}
	switch eventType {
	case cgEventMouseMoved, cgEventLeftMouseDragged, cgEventRightMouseDragged, cgEventOtherMouseDragged:
		if d.capturePointer {
			dx := int(cgEventGetIntegerValueField(event, cgFieldMouseDeltaX))
			dy := int(cgEventGetIntegerValueField(event, cgFieldMouseDeltaY))
			// Background apps cannot rely on disassociation alone. Keep
			// the local cursor fixed without altering the hardware deltas.
			if cgEventGetLocation(event) != d.anchor {
				cgWarpMouseCursorPosition(d.anchor)
			}
			if dx != 0 || dy != 0 {
				d.decide(protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: dx, Y: dy}})
			}
			return true
		}
		loc := cgEventGetLocation(event)
		p := protocol.Point{X: int(loc.X), Y: int(loc.Y)}
		d.clicks.moved(p)
		if d.observePointer || p.X <= d.rect.X || p.Y <= d.rect.Y || p.X >= d.rect.X+d.rect.W-1 || p.Y >= d.rect.Y+d.rect.H-1 {
			res := d.decide(protocol.Event{Kind: protocol.Move, Point: p, Held: eventType != cgEventMouseMoved})
			return res.Consume || d.capturePointer
		}
		return d.capturePointer

	case cgEventLeftMouseDown, cgEventLeftMouseUp, cgEventRightMouseDown, cgEventRightMouseUp, cgEventOtherMouseDown, cgEventOtherMouseUp:
		d.clicks = macClickSequence{}
		wasActive := d.capturePointer
		if !wasActive && !d.observePointer {
			return false
		}
		var id uint16
		var down bool
		switch eventType {
		case cgEventLeftMouseDown, cgEventLeftMouseUp:
			id, down = 1, eventType == cgEventLeftMouseDown
		case cgEventRightMouseDown, cgEventRightMouseUp:
			id, down = 3, eventType == cgEventRightMouseDown
		case cgEventOtherMouseDown, cgEventOtherMouseUp:
			btn := cgEventGetIntegerValueField(event, cgFieldMouseButtonNumber)
			id, down = uint16(btn+1), eventType == cgEventOtherMouseDown
			if btn == 2 {
				id = 2
			}
		}
		kind := protocol.ButtonUp
		if down {
			kind = protocol.ButtonDown
		}
		res := d.decide(protocol.Event{Kind: kind, ID: id})
		return wasActive || res.Consume

	case cgEventScrollWheel:
		if !d.capturePointer {
			return false
		}
		dy := int(cgEventGetIntegerValueField(event, cgFieldScrollDeltaAxis1)) * 120
		dx := int(cgEventGetIntegerValueField(event, cgFieldScrollDeltaAxis2)) * 120
		if dx != 0 || dy != 0 {
			d.decide(protocol.Event{Kind: protocol.Wheel, Point: protocol.Point{X: dx, Y: dy}})
		}
		return true

	case cgEventFlagsChanged:
		if d.captureKeyboard || !d.macShortcuts.Enabled {
			return false
		}
		code := uint16(cgEventGetIntegerValueField(event, cgFieldKeyboardKeycode))
		mods := macFlagsToMods(cgEventGetFlags(event))
		key := macCodeToKey[code]
		kind := protocol.KeyUp
		if (key == keyLeftCommand || key == keyRightCommand) && mods&protocol.Super != 0 {
			kind = protocol.KeyDown
		}
		return d.mapLocalKey(proxy, event, protocol.Event{Kind: kind, Key: key, ID: code + 1, Mods: mods})

	case cgEventKeyDown, cgEventKeyUp:
		keycode := uint16(cgEventGetIntegerValueField(event, cgFieldKeyboardKeycode))
		mods := macFlagsToMods(cgEventGetFlags(event))
		key := macCodeToKey[keycode]
		if key == 0 {
			return d.captureKeyboard
		}
		kind := protocol.KeyUp
		if eventType == cgEventKeyDown {
			kind = protocol.KeyDown
		}
		e := protocol.Event{Kind: kind, Key: key, ID: keycode + 1, Mods: mods, Count: 1}
		if !d.captureKeyboard {
			hasHotkeyMod := mods&(protocol.Control|protocol.Alt|protocol.Super) != 0
			isFnKey := key >= 0xefbe && key <= 0xefc9 // F1-F12
			if eventType == cgEventKeyDown && (d.leaderPending || hasHotkeyMod || isFnKey) {
				e.Local = true
				if res := d.decide(e); res.Consume || d.captureKeyboard {
					return true
				}
			}
			return d.macShortcuts.Enabled && d.mapLocalKey(proxy, event, e)
		}
		d.decide(e)
		return true
	}
	return false
}

// Tap-posted events run before the callback returns its original event.
// This puts Command down before Tab and the Win tap action after Command up.
func (d *darwinDesktop) mapLocalKey(proxy, event uintptr, e protocol.Event) bool {
	pass := false
	d.macKeys.Map(e, d.macShortcuts, func(out protocol.Event) {
		if out.ID == e.ID {
			if out.Mods != e.Mods {
				flags := cgEventGetFlags(event) &^ modsToMacFlags(e.Mods)
				cgEventSetFlags(event, flags|modsToMacFlags(out.Mods))
			}
			if out.Key != e.Key {
				cgEventSetIntegerValueField(event, cgFieldKeyboardKeycode, int64(keyToMacCode[out.Key]))
			}
			pass = true
			return
		}
		if pass {
			cgEventTapPostEvent(proxy, event)
			pass = false
		}
		if ev := makeDarwinKey(out); ev != 0 {
			cgEventSetIntegerValueField(ev, cgFieldSourceUserData, darwinInputMark)
			cgEventTapPostEvent(proxy, ev)
			cfRelease(ev)
		}
	})
	return !pass
}

// Windows sends individual button transitions. AppKit expects the same
// click count on both halves of each click in a multi-click sequence.
type macClickSequence struct {
	button   uint16
	pos      protocol.Point
	pressed  time.Time
	released bool
	count    int64
}

func (s *macClickSequence) moved(p protocol.Point) {
	// Allow small hand movements but break the sequence after a drag,
	// even if the pointer later comes back to the original spot.
	const slop = 4
	dx, dy := p.X-s.pos.X, p.Y-s.pos.Y
	if dx < -slop || dx > slop || dy < -slop || dy > slop {
		s.pressed = time.Time{}
	}
}

func (s *macClickSequence) buttonEvent(id uint16, down bool, p protocol.Point, now time.Time) int64 {
	s.moved(p)
	if !down {
		if id != s.button {
			return 1
		}
		s.released = true
		return s.count
	}
	count := int64(1)
	if s.released && id == s.button && !s.pressed.IsZero() {
		// The CLI may run without AppKit. The desktop app follows the
		// system setting, including changes made while Seam is running.
		interval := 500 * time.Millisecond
		if cls := objc.GetClass("NSEvent"); cls != 0 {
			seconds := objc.Send[float64](objc.ID(cls), objc.RegisterName("doubleClickInterval"))
			if seconds > 0 {
				interval = time.Duration(seconds * float64(time.Second))
			}
		}
		if now.Sub(s.pressed) <= interval {
			count = s.count + 1
		}
	}
	*s = macClickSequence{button: id, pos: p, pressed: now, count: count}
	return count
}

func (d *darwinDesktop) Inject(e protocol.Event) error {
	if d.revoked.Load() {
		return ErrAccessibility
	}
	post := func(ev uintptr) {
		if ev == 0 {
			return
		}
		cgEventSetIntegerValueField(ev, cgFieldSourceUserData, darwinInputMark)
		cgEventPost(0, ev)
		cfRelease(ev)
	}

	switch e.Kind {
	case protocol.Move, protocol.Relative:
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.capturePointer {
			return nil
		}
		if e.Kind == protocol.Relative {
			current, ok := d.PointerPosition()
			if !ok {
				return errors.New("cannot read macOS cursor position")
			}
			e.X += current.X
			e.Y += current.Y
		}
		clamped := d.rect.Clamp(e.Point)
		d.clicks.moved(clamped)
		pos := cgPoint{X: float64(clamped.X), Y: float64(clamped.Y)}
		// Quartz does not turn synthetic mouseMoved events into drags.
		// Use the held button even when another button is released mid-drag.
		kind, btn := uint32(cgEventMouseMoved), uint32(0)
		if d.injectedButtons != 0 {
			btn = uint32(bits.TrailingZeros32(d.injectedButtons))
			switch btn {
			case 0:
				kind = cgEventLeftMouseDragged
			case 1:
				kind = cgEventRightMouseDragged
			default:
				kind = cgEventOtherMouseDragged
			}
		}
		ev := cgEventCreateMouseEvent(0, kind, pos, btn)
		if ev == 0 {
			return errors.New("cannot create macOS mouse motion event")
		}
		if d.injectedButtons != 0 {
			cgEventSetIntegerValueField(ev, cgFieldMouseDeltaX, int64(clamped.X-d.dragPos.X))
			cgEventSetIntegerValueField(ev, cgFieldMouseDeltaY, int64(clamped.Y-d.dragPos.Y))
			d.dragPos = clamped
		}
		cgWarpMouseCursorPosition(pos)
		post(ev)
	case protocol.ButtonDown, protocol.ButtonUp:
		d.mu.Lock()
		defer d.mu.Unlock()
		if e.ID == 0 || e.ID > 32 || (d.capturePointer && e.Kind == protocol.ButtonDown) {
			return nil
		}
		current, ok := d.PointerPosition()
		if !ok {
			return errors.New("cannot read macOS cursor position")
		}
		pos := cgPoint{X: float64(current.X), Y: float64(current.Y)}
		down := e.Kind == protocol.ButtonDown
		var etype, btn uint32
		switch e.ID {
		case 1:
			btn = 0
			etype = cgEventLeftMouseUp
			if down {
				etype = cgEventLeftMouseDown
			}
		case 3:
			btn = 1
			etype = cgEventRightMouseUp
			if down {
				etype = cgEventRightMouseDown
			}
		default:
			btn = 2
			if e.ID > 3 {
				btn = uint32(e.ID - 1)
			}
			etype = cgEventOtherMouseUp
			if down {
				etype = cgEventOtherMouseDown
			}
		}
		ev := cgEventCreateMouseEvent(0, etype, pos, btn)
		if ev == 0 {
			return errors.New("cannot create macOS mouse button event")
		}
		count := d.clicks.buttonEvent(e.ID, down, current, time.Now())
		cgEventSetIntegerValueField(ev, cgFieldMouseClickState, count)
		if down {
			d.injectedButtons |= 1 << btn
			d.dragPos = current
		} else {
			d.injectedButtons &^= 1 << btn
		}
		post(ev)
	case protocol.Wheel:
		dy := int32(e.Y / 120)
		if dy == 0 && e.Y != 0 {
			if e.Y > 0 {
				dy = 1
			} else {
				dy = -1
			}
		}
		dx := int32(e.X / 120)
		if dx == 0 && e.X != 0 {
			if e.X > 0 {
				dx = 1
			} else {
				dx = -1
			}
		}
		post(cgEventCreateScrollWheelEvent(0, 1, 2, dy, dx, 0))
	case protocol.KeyDown, protocol.KeyUp, protocol.KeyRepeat:
		post(makeDarwinKey(e))
	case protocol.Gesture:
		return injectDarwinGesture(e.Key, post)
	}
	return nil
}

func makeDarwinKey(e protocol.Event) uintptr {
	code, ok := keyToMacCode[e.Key]
	if !ok {
		return 0
	}
	ev := cgEventCreateKeyboardEvent(0, code, e.Kind != protocol.KeyUp)
	if ev != 0 {
		// A zero mask explicitly clears the last remote modifier.
		cgEventSetFlags(ev, modsToMacFlags(e.Mods))
	}
	return ev
}
