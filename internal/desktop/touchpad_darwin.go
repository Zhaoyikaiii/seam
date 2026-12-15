// SPDX-License-Identifier: GPL-2.0-only

//go:build darwin

package desktop

import (
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"deskflow-go/internal/protocol"

	"github.com/ebitengine/purego"
)

type mtTouch struct {
	frame      int32
	_          int32
	timestamp  float64
	identifier int32
	state      int32
	foo3       int32
	foo4       int32
	normPosX   float32
	normPosY   float32
	normVelX   float32
	normVelY   float32
	size       float32
	zero1      int32
	angle      float32
	majorAxis  float32
	minorAxis  float32
	mmPosX     float32
	mmPosY     float32
	mmVelX     float32
	mmVelY     float32
	zero2      [2]int32
	unknown    float32
}

var (
	mtOnce  sync.Once
	mtReady bool

	cfArrayGetCount        func(uintptr) int64
	cfArrayGetValueAtIndex func(uintptr, int64) uintptr

	mtDeviceCreateList              func() uintptr
	mtRegisterContactFrameCallback  func(uintptr, uintptr)
	mtUnregisterContactFrameCallback func(uintptr, uintptr)
	mtDeviceStart                   func(uintptr, int32)
	mtDeviceStop                    func(uintptr)

	activeDarwinTouchpad atomic.Pointer[darwinTouchpad]
	mtCallbackPtr        uintptr
)

type darwinTouchpad struct {
	devices   []uintptr
	rec       GestureRecognizer
	onGesture func(uint16)
}

func initMultitouch() bool {
	mtOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		mt, err := purego.Dlopen("/System/Library/PrivateFrameworks/MultitouchSupport.framework/MultitouchSupport", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&cfArrayGetCount, cf, "CFArrayGetCount")
		purego.RegisterLibFunc(&cfArrayGetValueAtIndex, cf, "CFArrayGetValueAtIndex")
		purego.RegisterLibFunc(&mtDeviceCreateList, mt, "MTDeviceCreateList")
		purego.RegisterLibFunc(&mtRegisterContactFrameCallback, mt, "MTRegisterContactFrameCallback")
		purego.RegisterLibFunc(&mtUnregisterContactFrameCallback, mt, "MTUnregisterContactFrameCallback")
		purego.RegisterLibFunc(&mtDeviceStart, mt, "MTDeviceStart")
		purego.RegisterLibFunc(&mtDeviceStop, mt, "MTDeviceStop")

		mtCallbackPtr = purego.NewCallback(func(_ uintptr, data uintptr, nFingers int32, _ float64, _ int32) int32 {
			tp := activeDarwinTouchpad.Load()
			if tp == nil || data == 0 || nFingers < 0 || nFingers > 32 {
				return 0
			}
			var contacts []TouchContact
			if nFingers > 0 {
				touches := unsafe.Slice((*mtTouch)(unsafe.Pointer(data)), int(nFingers))
				contacts = make([]TouchContact, 0, len(touches))
				for _, t := range touches {
					if t.state != 4 { // 4 = actively touching surface
						continue
					}
					contacts = append(contacts, TouchContact{
						ID: uint32(t.identifier),
						X:  float64(t.normPosX),
						Y:  1.0 - float64(t.normPosY), // convert macOS bottom-up Y to top-down
					})
				}
			}
			if gesture := tp.rec.Feed(contacts, time.Now()); gesture != 0 && tp.onGesture != nil {
				tp.onGesture(gesture)
			}
			return 0
		})
		mtReady = true
	})
	return mtReady
}

func openDarwinTouchpad(onGesture func(uint16)) *darwinTouchpad {
	if !initMultitouch() {
		return nil
	}
	list := mtDeviceCreateList()
	if list == 0 {
		return nil
	}
	defer cfRelease(list)
	count := cfArrayGetCount(list)
	if count <= 0 {
		return nil
	}
	tp := &darwinTouchpad{
		devices:   make([]uintptr, 0, count),
		onGesture: onGesture,
	}
	activeDarwinTouchpad.Store(tp)
	for i := int64(0); i < count; i++ {
		dev := cfArrayGetValueAtIndex(list, i)
		if dev == 0 {
			continue
		}
		mtRegisterContactFrameCallback(dev, mtCallbackPtr)
		mtDeviceStart(dev, 0)
		tp.devices = append(tp.devices, dev)
	}
	if len(tp.devices) == 0 {
		activeDarwinTouchpad.Store(nil)
		return nil
	}
	return tp
}

func (tp *darwinTouchpad) close() {
	if tp == nil {
		return
	}
	activeDarwinTouchpad.CompareAndSwap(tp, nil)
	for _, dev := range tp.devices {
		mtUnregisterContactFrameCallback(dev, mtCallbackPtr)
		mtDeviceStop(dev)
	}
	tp.devices = nil
}

func injectDarwinGesture(action uint16, post func(uintptr)) error {
	postKeyChord := func(keyCode uint16, flags uint64) {
		if down := cgEventCreateKeyboardEvent(0, keyCode, true); down != 0 {
			if flags != 0 {
				cgEventSetFlags(down, flags)
			}
			post(down)
		}
		if up := cgEventCreateKeyboardEvent(0, keyCode, false); up != 0 {
			if flags != 0 {
				cgEventSetFlags(up, flags)
			}
			post(up)
		}
	}

	const (
		flagControl = 1 << 18
		flagCommand = 1 << 20
	)
	switch action {
	case protocol.GestureActionMissionControl:
		// Launch Mission Control directly (works regardless of customized Ctrl+Up shortcut).
		if err := exec.Command("/usr/bin/open", "-a", "Mission Control").Start(); err != nil {
			postKeyChord(126, flagControl) // fallback: Ctrl + Up
		}
	case protocol.GestureActionAppExpose:
		postKeyChord(125, flagControl) // Ctrl + Down
	case protocol.GestureActionShowDesktop:
		postKeyChord(103, 0) // F11 (Show Desktop)
	case protocol.GestureActionSwitchApp:
		postKeyChord(48, flagCommand) // Cmd + Tab
	case protocol.GestureActionSpacePrev:
		postKeyChord(123, flagControl) // Ctrl + Left
	case protocol.GestureActionSpaceNext:
		postKeyChord(124, flagControl) // Ctrl + Right
	}
	return nil
}
