// SPDX-License-Identifier: GPL-2.0-only

package desktop

import "github.com/ebitengine/purego"

// WindowServer creates the Dock's swipe stream after the HID tap. These
// private Quartz fields describe the swipe and its companion gesture events.
// Restrict filtering to known horizontal and vertical Dock swipes.
const (
	cgEventGesture      = 29
	cgEventDockControl  = 30
	cgFieldGestureType  = 110
	cgFieldSwipeAxis    = 123
	cgFieldGesturePhase = 132
	cgDockSwipe         = 23
	cgSwipeHorizontal   = 1
	cgSwipeVertical     = 2
	cgPhaseBegan        = 1
	cgPhaseChanged      = 2
	cgPhaseEnded        = 4
	cgPhaseCancelled    = 8
	cgPhaseMayBegin     = 128
)

var darwinSwipeCallback = purego.NewCallback(func(_ uintptr, kind uint32, event uintptr, _ uintptr) uintptr {
	d := currentDarwin.Load()
	if d == nil {
		return event
	}
	if kind == cgEventTapDisabledTimeout {
		d.mu.Lock()
		d.swiping = false
		d.mu.Unlock()
		if d.swipeTap != 0 {
			cgEventTapEnable(d.swipeTap, true)
		}
		return event
	}
	if d.consumeSwipe(kind, event) {
		return 0
	}
	return event
})

func (d *darwinDesktop) consumeSwipe(kind uint32, event uintptr) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.captureSwipes || event == 0 || cgEventGetIntegerValueField(event, cgFieldSourceUserData) == darwinInputMark {
		return false
	}
	if kind == cgEventGesture {
		return d.swiping
	}
	if kind != cgEventDockControl || cgEventGetIntegerValueField(event, cgFieldGestureType) != cgDockSwipe {
		return false
	}
	axis := cgEventGetIntegerValueField(event, cgFieldSwipeAxis)
	if axis != cgSwipeHorizontal && axis != cgSwipeVertical {
		d.swiping = false
		return false
	}
	switch cgEventGetIntegerValueField(event, cgFieldGesturePhase) {
	case cgPhaseMayBegin:
		return true
	case cgPhaseBegan, cgPhaseChanged:
		d.swiping = true
		return true
	case cgPhaseEnded, cgPhaseCancelled:
		// Let locally started gestures finish if focus just crossed.
		block := d.swiping
		d.swiping = false
		return block
	}
	return false
}

// Only the raw contact recognizer forwards actions. The session tap just
// stops the same physical swipe from also switching Spaces or opening the
// Mac's Mission Control. Failure to install it must not stop ordinary input.
func (d *darwinDesktop) installSwipeTap(loop uintptr) func() {
	const mask = 1<<cgEventGesture | 1<<cgEventDockControl
	tap := cgEventTapCreate(1, 0, 0, mask, darwinSwipeCallback, 0)
	if tap == 0 {
		return func() {}
	}
	source := cfMachPortCreateRunLoopSource(0, tap, 0)
	if source == 0 {
		cfRelease(tap)
		return func() {}
	}
	d.swipeTap = tap
	cfRunLoopAddSource(loop, source, cfRunLoopCommonModes)
	cgEventTapEnable(tap, true)
	return func() {
		cgEventTapEnable(tap, false)
		cfMachPortInvalidate(tap)
		d.swipeTap = 0
		cfRelease(source)
		cfRelease(tap)
	}
}
