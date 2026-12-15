//go:build darwin

// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"deskflow-go/internal/protocol"

	"github.com/ebitengine/purego"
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

	axIsProcessTrusted               func() bool
	cgMainDisplayID                  func() uint32
	cgDisplayBounds                  func(uint32) cgRect
	cgWarpMouseCursorPosition        func(cgPoint) int32
	cgAssociateMouseCursor           func(bool) int32
	cgEventTapCreate                 func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr
	cgEventTapEnable                 func(uintptr, bool)
	cgEventGetIntegerValueField      func(uintptr, uint32) int64
	cgEventSetIntegerValueField      func(uintptr, uint32, int64)
	cgEventGetLocation               func(uintptr) cgPoint
	cgEventGetFlags                  func(uintptr) uint64
	cgEventSetFlags                  func(uintptr, uint64)
	cgEventCreateMouseEvent          func(uintptr, uint32, cgPoint, uint32) uintptr
	cgEventCreateKeyboardEvent       func(uintptr, uint16, bool) uintptr
	cgEventCreateScrollWheelEvent    func(uintptr, uint32, uint32, int32, int32) uintptr
	cgEventPost                      func(uint32, uintptr)
	cfMachPortCreateRunLoopSource    func(uintptr, uintptr, int64) uintptr
	cfRunLoopGetCurrent              func() uintptr
	cfRunLoopAddSource               func(uintptr, uintptr, uintptr)
	cfRunLoopRun                     func()
	cfRunLoopStop                    func(uintptr)
	cfRelease                        func(uintptr)
	cfRunLoopCommonModes             uintptr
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
		purego.RegisterLibFunc(&cgEventTapCreate, cg, "CGEventTapCreate")
		purego.RegisterLibFunc(&cgEventTapEnable, cg, "CGEventTapEnable")
		purego.RegisterLibFunc(&cgEventGetIntegerValueField, cg, "CGEventGetIntegerValueField")
		purego.RegisterLibFunc(&cgEventSetIntegerValueField, cg, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&cgEventGetLocation, cg, "CGEventGetLocation")
		purego.RegisterLibFunc(&cgEventGetFlags, cg, "CGEventGetFlags")
		purego.RegisterLibFunc(&cgEventSetFlags, cg, "CGEventSetFlags")
		purego.RegisterLibFunc(&cgEventCreateMouseEvent, cg, "CGEventCreateMouseEvent")
		purego.RegisterLibFunc(&cgEventCreateKeyboardEvent, cg, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&cgEventCreateScrollWheelEvent, cg, "CGEventCreateScrollWheelEvent")
		purego.RegisterLibFunc(&cgEventPost, cg, "CGEventPost")
		purego.RegisterLibFunc(&cfMachPortCreateRunLoopSource, cf, "CFMachPortCreateRunLoopSource")
		purego.RegisterLibFunc(&cfRunLoopGetCurrent, cf, "CFRunLoopGetCurrent")
		purego.RegisterLibFunc(&cfRunLoopAddSource, cf, "CFRunLoopAddSource")
		purego.RegisterLibFunc(&cfRunLoopRun, cf, "CFRunLoopRun")
		purego.RegisterLibFunc(&cfRunLoopStop, cf, "CFRunLoopStop")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
		sym, err := purego.Dlsym(cf, "kCFRunLoopCommonModes")
		if err != nil {
			darwinErr = fmt.Errorf("resolve kCFRunLoopCommonModes: %w", err)
			return
		}
		cfRunLoopCommonModes = *(*uintptr)(unsafe.Add(unsafe.Pointer(nil), sym))
	})
	return darwinErr
}

type darwinDesktop struct {
	rect      protocol.Rect
	clipboard bool
	mu        sync.Mutex
	lastPos   cgPoint

	handle                          func(protocol.Event) Decision
	capturePointer, captureKeyboard bool
	leaderPending                   bool
	tap                             uintptr
	runLoop                         atomic.Uintptr
	wakeCh                          chan struct{}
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
	if d.handleTap(eventType, event) {
		return 0 // swallow event
	}
	return event
})

func Open(clipboard bool) (Desktop, error) {
	if err := loadDarwinFrameworks(); err != nil {
		return nil, err
	}
	if !axIsProcessTrusted() {
		return nil, errors.New("macOS 需要先在「系统设置 → 隐私与安全性 → 辅助功能 / 输入监控」中授权本应用")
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
		rect:      rect,
		clipboard: clipboard,
		lastPos:   cgPoint{X: float64(rect.Center().X), Y: float64(rect.Center().Y)},
		wakeCh:    make(chan struct{}, 1),
	}, nil
}

func (d *darwinDesktop) Bounds() protocol.Rect { return d.rect }
func (d *darwinDesktop) Close()                {}

func (d *darwinDesktop) Wake() {
	select {
	case d.wakeCh <- struct{}{}:
	default:
	}
	// Re-sync capture state safely via a synthetic check event handled on the capture side.
	if d.handle != nil {
		d.decide(protocol.Event{Kind: protocol.Check})
	}
}

func (d *darwinDesktop) Capture(ctx context.Context, handle func(protocol.Event) Decision) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	d.handle = handle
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

	tap := cgEventTapCreate(1, 0, 0, mask, darwinTapCallback, 0)
	if tap == 0 {
		return errors.New("无法创建 macOS 事件拦截器（请确认已授予辅助功能与输入监控权限）")
	}
	d.tap = tap
	defer func() {
		cgEventTapEnable(tap, false)
		cgAssociateMouseCursor(true)
		cfRelease(tap)
		d.tap = 0
	}()

	source := cfMachPortCreateRunLoopSource(0, tap, 0)
	if source == 0 {
		return errors.New("failed to create CFRunLoopSource for event tap")
	}
	defer cfRelease(source)

	loop := cfRunLoopGetCurrent()
	d.runLoop.Store(loop)
	defer d.runLoop.Store(0)

	cfRunLoopAddSource(loop, source, cfRunLoopCommonModes)
	cgEventTapEnable(tap, true)

	tp := openDarwinTouchpad(func(gesture uint16) {
		d.decide(protocol.Event{Kind: protocol.Gesture, Key: gesture, Local: true})
	})
	defer tp.close()

	// Apply initial capture state immediately in case routing is already active.
	d.decide(protocol.Event{Kind: protocol.Check})

	stop := context.AfterFunc(ctx, func() {
		if rl := d.runLoop.Load(); rl != 0 {
			cfRunLoopStop(rl)
		}
	})
	defer stop()

	cfRunLoopRun()
	if d.capturePointer || d.captureKeyboard {
		d.decide(protocol.Event{Kind: protocol.Reset})
	}
	return nil
}

func (d *darwinDesktop) decide(e protocol.Event) Decision {
	decision := d.handle(e)
	nextPtr := decision.PointerActive()
	nextKey := decision.KeyboardActive()
	if !d.capturePointer && nextPtr {
		cgAssociateMouseCursor(false)
	} else if d.capturePointer && !nextPtr {
		cgAssociateMouseCursor(true)
	}
	d.capturePointer = nextPtr
	d.captureKeyboard = nextKey
	d.leaderPending = decision.LeaderPending
	if decision.Warp {
		pt := cgPoint{X: float64(decision.Point.X), Y: float64(decision.Point.Y)}
		cgWarpMouseCursorPosition(pt)
	}
	return decision
}

func (d *darwinDesktop) handleTap(eventType uint32, event uintptr) bool {
	if cgEventGetIntegerValueField(event, cgFieldSourceUserData) == darwinInputMark {
		return false
	}
	switch eventType {
	case cgEventMouseMoved, cgEventLeftMouseDragged, cgEventRightMouseDragged, cgEventOtherMouseDragged:
		if d.capturePointer {
			dx := int(cgEventGetIntegerValueField(event, cgFieldMouseDeltaX))
			dy := int(cgEventGetIntegerValueField(event, cgFieldMouseDeltaY))
			if dx != 0 || dy != 0 {
				d.decide(protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: dx, Y: dy}})
			}
			return true
		}
		loc := cgEventGetLocation(event)
		p := protocol.Point{X: int(loc.X), Y: int(loc.Y)}
		if !d.rect.Contains(p) || p.X <= d.rect.X || p.Y <= d.rect.Y || p.X >= d.rect.X+d.rect.W-1 || p.Y >= d.rect.Y+d.rect.H-1 {
			d.decide(protocol.Event{Kind: protocol.Move, Point: p})
		}
		return d.capturePointer

	case cgEventLeftMouseDown, cgEventLeftMouseUp, cgEventRightMouseDown, cgEventRightMouseUp, cgEventOtherMouseDown, cgEventOtherMouseUp:
		if !d.capturePointer {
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
		d.decide(protocol.Event{Kind: kind, ID: id})
		return true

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

	case cgEventKeyDown, cgEventKeyUp:
		keycode := uint16(cgEventGetIntegerValueField(event, cgFieldKeyboardKeycode))
		mods := macFlagsToMods(cgEventGetFlags(event))
		key := macCodeToKey[keycode]
		if key == 0 {
			return d.captureKeyboard
		}
		if !d.captureKeyboard {
			hasHotkeyMod := mods&(protocol.Control|protocol.Alt|protocol.Super) != 0
			isFnKey := key >= 0xefbe && key <= 0xefc9 // F1-F12
			if eventType == cgEventKeyDown && (d.leaderPending || hasHotkeyMod || isFnKey) {
				res := d.decide(protocol.Event{Kind: protocol.KeyDown, Key: key, ID: keycode + 1, Mods: mods, Count: 1, Local: true})
				return res.Consume || d.captureKeyboard
			}
			return false
		}
		kind := protocol.KeyUp
		if eventType == cgEventKeyDown {
			kind = protocol.KeyDown
		}
		d.decide(protocol.Event{Kind: kind, Key: key, ID: keycode + 1, Mods: mods, Count: 1})
		return true
	}
	return false
}

func (d *darwinDesktop) Inject(e protocol.Event) error {
	d.mu.Lock()
	pos := d.lastPos
	d.mu.Unlock()

	post := func(ev uintptr) {
		if ev == 0 {
			return
		}
		cgEventSetIntegerValueField(ev, cgFieldSourceUserData, darwinInputMark)
		cgEventPost(0, ev)
		cfRelease(ev)
	}

	switch e.Kind {
	case protocol.Move:
		clamped := d.rect.Clamp(e.Point)
		pos = cgPoint{X: float64(clamped.X), Y: float64(clamped.Y)}
		d.mu.Lock()
		d.lastPos = pos
		d.mu.Unlock()
		cgWarpMouseCursorPosition(pos)
		post(cgEventCreateMouseEvent(0, cgEventMouseMoved, pos, 0))
	case protocol.Relative:
		clamped := d.rect.Clamp(protocol.Point{X: int(pos.X) + e.X, Y: int(pos.Y) + e.Y})
		pos = cgPoint{X: float64(clamped.X), Y: float64(clamped.Y)}
		d.mu.Lock()
		d.lastPos = pos
		d.mu.Unlock()
		cgWarpMouseCursorPosition(pos)
		post(cgEventCreateMouseEvent(0, cgEventMouseMoved, pos, 0))
	case protocol.ButtonDown, protocol.ButtonUp:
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
			etype = cgEventOtherMouseUp
			if down {
				etype = cgEventOtherMouseDown
			}
		}
		post(cgEventCreateMouseEvent(0, etype, pos, btn))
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
		post(cgEventCreateScrollWheelEvent(0, 1, 2, dy, dx))
	case protocol.KeyDown, protocol.KeyUp, protocol.KeyRepeat:
		code, ok := keyToMacCode[e.Key]
		if !ok {
			return nil
		}
		ev := cgEventCreateKeyboardEvent(0, code, e.Kind != protocol.KeyUp)
		if ev != 0 {
			if flags := modsToMacFlags(e.Mods); flags != 0 {
				cgEventSetFlags(ev, flags)
			}
			post(ev)
		}
	case protocol.Gesture:
		return injectDarwinGesture(e.Key, post)
	}
	return nil
}
