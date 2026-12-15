// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"seam/internal/protocol"
)

var (
	user32              = syscall.NewLazyDLL("user32.dll")
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	getSystemMetrics    = user32.NewProc("GetSystemMetrics")
	setDPI              = user32.NewProc("SetProcessDpiAwarenessContext")
	setHook             = user32.NewProc("SetWindowsHookExW")
	unhook              = user32.NewProc("UnhookWindowsHookEx")
	nextHook            = user32.NewProc("CallNextHookEx")
	getMessage          = user32.NewProc("GetMessageW")
	peekMessage         = user32.NewProc("PeekMessageW")
	postThreadMessage   = user32.NewProc("PostThreadMessageW")
	getAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	getCursorPos        = user32.NewProc("GetCursorPos")
	getCurrentThreadID  = kernel32.NewProc("GetCurrentThreadId")
	getModuleHandle     = kernel32.NewProc("GetModuleHandleW")
	sendInput           = user32.NewProc("SendInput")
	getForegroundWindow = user32.NewProc("GetForegroundWindow")
	getWindowThread     = user32.NewProc("GetWindowThreadProcessId")
	getKeyboardLayout   = user32.NewProc("GetKeyboardLayout")
	toUnicode           = user32.NewProc("ToUnicodeEx")
	vkKeyScan           = user32.NewProc("VkKeyScanExW")
	getKeyState         = user32.NewProc("GetKeyState")
)

const (
	wmQuit    = 0x12
	wmWake    = 0x8001
	wmWarp    = 0x8002
	wmSwipes  = 0x8003
	inputMark = 0x4466476f
)

type winDesktop struct {
	rect     protocol.Rect
	thread   atomic.Uint32
	sentKeys map[uint16]keyboardInput
	// Everything below is accessed only on the hook's message thread.
	handle                          func(protocol.Event) Decision
	capturePointer, captureKeyboard bool
	observePointer                  bool
	leaderPending                   bool
	warpPending                     bool
	warp                            protocol.Point
	keys                            [256]bool
	forwarded                       [256]uint16
	blockedKey                      [256]bool
	buttons                         [6]bool
	blockedButton                   [6]bool
	keyCount, buttonCount           int
	touchpad                        *winTouchpad
	scroll                          twoFingerScroll
	swipes                          *winSwipeCapture
	captureSwipes                   bool
}

type winPoint struct{ x, y int32 }
type winMessage struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	pos            winPoint
	private        uint32
}
type hookMouse struct {
	point             winPoint
	data, flags, time uint32
	extra             uintptr
}
type hookKey struct {
	vk, scan, flags, time uint32
	extra                 uintptr
}
type mouseInput struct {
	x, y              int32
	data, flags, time uint32
	extra             uintptr
}
type keyboardInput struct {
	vk, scan    uint16
	flags, time uint32
	extra       uintptr
}
type winInput struct {
	kind  uint32
	mouse mouseInput
}

func Open(_ bool) (Desktop, error) {
	if setDPI.Find() == nil {
		setDPI.Call(^uintptr(3))
	}
	metric := func(n uintptr) int {
		value, _, _ := getSystemMetrics.Call(n)
		return int(int32(value))
	}
	r := protocol.Rect{X: metric(76), Y: metric(77), W: metric(78), H: metric(79)}
	if !r.Valid() {
		return nil, fmt.Errorf("unsupported Windows virtual desktop bounds: %+v", r)
	}
	return &winDesktop{rect: r, sentKeys: make(map[uint16]keyboardInput)}, nil
}

func (d *winDesktop) Bounds() protocol.Rect { return d.rect }
func (d *winDesktop) Close()                {}

func (d *winDesktop) PointerPosition() (protocol.Point, bool) {
	var p winPoint
	ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return protocol.Point{X: int(p.x), Y: int(p.y)}, ok != 0
}

func (d *winDesktop) Wake() {
	if id := d.thread.Load(); id != 0 {
		postThreadMessage.Call(uintptr(id), wmWake, 0, 0)
	}
}

// The same callback addresses are reused for every Capture call.
var (
	currentCapture atomic.Pointer[winDesktop]
	mouseCallback  = syscall.NewCallback(func(code, wparam uintptr, data *hookMouse) uintptr {
		d := currentCapture.Load()
		if int32(code) == 0 && d != nil && d.mouseEvent(wparam, data) {
			return 1
		}
		ret, _, _ := nextHook.Call(0, code, wparam, uintptr(unsafe.Pointer(data)))
		return ret
	})
	keyCallback = syscall.NewCallback(func(code, wparam uintptr, data *hookKey) uintptr {
		d := currentCapture.Load()
		if int32(code) == 0 && d != nil && d.keyEvent(data) {
			return 1
		}
		ret, _, _ := nextHook.Call(0, code, wparam, uintptr(unsafe.Pointer(data)))
		return ret
	})
)

func (d *winDesktop) Capture(ctx context.Context, handle func(protocol.Event) Decision) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d.handle = handle
	if !currentCapture.CompareAndSwap(nil, d) {
		return errors.New("a Windows capture backend is already running in this process")
	}
	defer currentCapture.Store(nil)
	var msg winMessage
	peekMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	thread, _, _ := getCurrentThreadID.Call()
	d.thread.Store(uint32(thread))
	defer d.thread.Store(0)
	module, _, _ := getModuleHandle.Call(0)
	keyHook, _, err := setHook.Call(13, keyCallback, module, 0)
	if keyHook == 0 {
		return winError("install keyboard hook", err)
	}
	defer unhook.Call(keyHook)
	mouseHook, _, err := setHook.Call(14, mouseCallback, module, 0)
	if mouseHook == 0 {
		return winError("install mouse hook", err)
	}
	defer unhook.Call(mouseHook)
	d.touchpad = openWinTouchpad(module, d.touchpadFrame)
	if d.touchpad != nil {
		d.swipes = openWinSwipeCapture(module)
	}
	defer func() {
		d.swipes.close()
		d.swipes = nil
		d.touchpad.close()
		d.touchpad = nil
	}()
	stop := context.AfterFunc(ctx, func() { postThreadMessage.Call(thread, wmQuit, 0, 0) })
	defer stop()
	defer func() {
		if d.capturePointer || d.captureKeyboard {
			d.decide(protocol.Event{Kind: protocol.Reset})
		}
		d.applyWarp()
	}()
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) == -1 {
			return winError("receive input message", err)
		}
		if result == 0 {
			return nil
		}
		switch msg.message {
		case wmWake:
			d.decide(protocol.Event{Kind: protocol.Check})
		case wmWarp:
			d.applyWarp()
		case wmSwipes:
			d.swipes.setActive(d.captureSwipes)
		default:
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}

func (d *winDesktop) decide(e protocol.Event) Decision {
	decision := d.handle(e)
	nextPtr := decision.PointerActive()
	nextKey := decision.KeyboardActive()
	if d.swipes != nil && d.captureSwipes != decision.CaptureSwipes {
		d.captureSwipes = decision.CaptureSwipes
		// Window activation and WinRT calls must stay out of the hook.
		postThreadMessage.Call(uintptr(d.thread.Load()), wmSwipes, 0, 0)
	}
	if d.capturePointer && !nextPtr {
		d.scroll = twoFingerScroll{}
		d.blockedButton = d.buttons
		clear(d.buttons[:])
		d.buttonCount = 0
	}
	if d.captureKeyboard && !nextKey {
		d.blockedKey = d.keys
		clear(d.keys[:])
		clear(d.forwarded[:])
		d.keyCount = 0
	}
	d.capturePointer = nextPtr
	d.observePointer = decision.ObservePointer
	d.captureKeyboard = nextKey
	d.leaderPending = decision.LeaderPending
	if nextPtr {
		// A previous return warp may still be queued on a fast recross.
		d.warpPending = false
	} else if decision.Warp {
		d.warp, d.warpPending = decision.Point, true
		postThreadMessage.Call(uintptr(d.thread.Load()), wmWarp, 0, 0)
	}
	return decision
}

func (d *winDesktop) applyWarp() {
	if d.warpPending {
		d.warpPending = false
		if err := injectMouse(d.rect, d.warp, 0x0001, 0, true); err != nil && (d.capturePointer || d.captureKeyboard) {
			d.decide(protocol.Event{Kind: protocol.Reset})
		}
	}
}

func (d *winDesktop) initiallyHeld() bool {
	if d.keyCount != 0 || d.buttonCount != 0 {
		return true
	}
	// A key or button may already have been down when the hooks were installed.
	for _, key := range [...]uintptr{1, 2, 4, 5, 6, 0x10, 0x11, 0x12, 0x5b, 0x5c} {
		v, _, _ := getAsyncKeyState.Call(key)
		if v&0x8000 != 0 {
			return true
		}
	}
	return false
}

func (d *winDesktop) mouseEvent(message uintptr, mouse *hookMouse) bool {
	if mouse.extra == inputMark {
		return false
	}
	wasActive := d.capturePointer
	switch message {
	case 0x200:
		p := protocol.Point{X: int(mouse.point.x), Y: int(mouse.point.y)}
		if d.capturePointer {
			// The hook sees the proposed position before Windows moves the
			// cursor. Swallowing it leaves the last visible position intact.
			if pos, ok := d.PointerPosition(); ok && p != pos {
				d.decide(protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: p.X - pos.X, Y: p.Y - pos.Y}})
			}
		} else {
			edge := p.X <= d.rect.X || p.Y <= d.rect.Y || p.X >= d.rect.X+d.rect.W-1 || p.Y >= d.rect.Y+d.rect.H-1
			if edge || d.observePointer {
				res := d.decide(protocol.Event{Kind: protocol.Move, Point: p, Held: edge && d.initiallyHeld()})
				return res.Consume || d.capturePointer
			}
		}
		return wasActive || d.capturePointer
	case 0x20a, 0x20e:
		if d.capturePointer {
			if d.scroll.duplicateWheel(time.Now()) {
				return true
			}
			wheel := protocol.Point{Y: int(int16(mouse.data >> 16))}
			if message == 0x20e {
				wheel.X, wheel.Y = wheel.Y, 0
			}
			d.decide(protocol.Event{Kind: protocol.Wheel, Point: wheel})
		}
		return wasActive
	}
	var id uint16
	var down bool
	switch message {
	case 0x201, 0x202:
		id, down = 1, message == 0x201
	case 0x207, 0x208:
		id, down = 2, message == 0x207
	case 0x204, 0x205:
		id, down = 3, message == 0x204
	case 0x20b, 0x20c:
		id, down = 3+uint16(mouse.data>>16), message == 0x20b
	}
	if id == 0 || id >= uint16(len(d.buttons)) {
		return false
	}
	if d.blockedButton[id] {
		d.blockedButton[id] = down
		return true
	}
	if d.buttons[id] != down {
		d.buttons[id] = down
		if down {
			d.buttonCount++
		} else {
			d.buttonCount--
		}
	}
	if wasActive || d.observePointer {
		kind := protocol.ButtonUp
		if down {
			kind = protocol.ButtonDown
		}
		res := d.decide(protocol.Event{Kind: kind, ID: id})
		return wasActive || res.Consume
	}
	return wasActive
}

func (d *winDesktop) mods() uint16 {
	var mods uint16
	if d.keys[0xa0] || d.keys[0xa1] {
		mods |= protocol.Shift
	}
	if d.keys[0xa2] || d.keys[0xa3] {
		mods |= protocol.Control
	}
	if d.keys[0xa4] || d.keys[0xa5] {
		mods |= protocol.Alt
	}
	if d.keys[0x5b] || d.keys[0x5c] {
		mods |= protocol.Super
	}
	return mods
}

func (d *winDesktop) keyEvent(key *hookKey) bool {
	if key.extra == inputMark || key.vk == 0 || key.vk >= uint32(len(d.keys)) {
		return false
	}
	vk := key.vk
	down := key.flags&0x80 == 0
	if d.blockedKey[vk] {
		d.blockedKey[vk] = down
		return true
	}
	wasDown := d.keys[vk]
	if wasDown != down {
		d.keys[vk] = down
		if down {
			d.keyCount++
		} else {
			d.keyCount--
		}
	}
	id := uint16(vk)
	if vk == 0x0d && key.flags&1 != 0 {
		id |= 0x100
	}
	mod := d.mods()
	if !d.captureKeyboard {
		isFnKey := vk >= 0x70 && vk <= 0x87 // F1-F24
		hasHotkeyMod := mod&(protocol.Control|protocol.Alt|protocol.Super) != 0
		if down && !wasDown && (d.leaderPending || hasHotkeyMod || isFnKey) {
			if value := winKeyID(vk, key.scan, key.flags, mod); value != 0 {
				res := d.decide(protocol.Event{Kind: protocol.KeyDown, Key: value, ID: id, Mods: mod, Count: 1, Local: true})
				if res.Consume || d.captureKeyboard {
					d.blockedKey[vk] = true
					return true
				}
			}
		}
		return false
	}
	kind := protocol.KeyUp
	value := d.forwarded[vk]
	if down && !wasDown {
		kind = protocol.KeyDown
		value = winKeyID(vk, key.scan, key.flags, mod)
		d.forwarded[vk] = value
	} else if down {
		kind = protocol.KeyRepeat
	} else {
		d.forwarded[vk] = 0
	}
	if value != 0 {
		d.decide(protocol.Event{Kind: kind, Key: value, ID: id, Mods: mod, Count: 1})
	}
	return true
}

func (d *winDesktop) Inject(e protocol.Event) error {
	switch e.Kind {
	case protocol.Move:
		return injectMouse(d.rect, e.Point, 0x0001, 0, true)
	case protocol.Relative:
		return injectMouse(d.rect, e.Point, 0x0001, 0, false)
	case protocol.Wheel:
		if e.Y != 0 {
			if err := injectMouse(d.rect, protocol.Point{}, 0x0800, uint32(e.Y), false); err != nil {
				return err
			}
		}
		if e.X != 0 {
			return injectMouse(d.rect, protocol.Point{}, 0x1000, uint32(e.X), false)
		}
	case protocol.ButtonUp, protocol.ButtonDown:
		if e.ID == 0 || e.ID > 5 {
			return nil
		}
		flags := [...]uint32{0, 0x2, 0x20, 0x8, 0x80, 0x80}
		flag := flags[e.ID]
		if e.Kind == protocol.ButtonUp {
			flag <<= 1
		}
		var data uint32
		if e.ID >= 4 {
			data = uint32(e.ID - 3)
		}
		return injectMouse(d.rect, protocol.Point{}, flag, data, false)
	case protocol.KeyDown, protocol.KeyUp, protocol.KeyRepeat:
		return d.injectKey(e)
	case protocol.Gesture:
		return injectWinGesture(e.Key)
	}
	return nil
}

func injectMouse(bounds protocol.Rect, p protocol.Point, flags, data uint32, absolute bool) error {
	if absolute {
		p = bounds.Clamp(p)
		p.X = ((p.X-bounds.X)*65536 + 32768) / bounds.W
		p.Y = ((p.Y-bounds.Y)*65536 + 32768) / bounds.H
		flags |= 0xc000
	}
	one := winInput{mouse: mouseInput{x: int32(p.X), y: int32(p.Y), data: data, flags: flags, extra: inputMark}}
	return submitInput(&one)
}

func submitInput(input *winInput) error {
	result, _, err := sendInput.Call(1, uintptr(unsafe.Pointer(input)), unsafe.Sizeof(*input))
	if result != 1 {
		return winError("SendInput", err)
	}
	return nil
}

func winError(op string, err error) error {
	if err == nil || err == syscall.Errno(0) {
		return fmt.Errorf("%s failed", op)
	}
	return fmt.Errorf("%s: %w", op, err)
}
