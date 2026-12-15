// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"testing"

	"seam/internal/protocol"
)

func TestMacSwipeInterception(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	// Build a Quartz event but never post it to the user's desktop.
	event := cgEventCreate(0)
	if event == 0 {
		t.Fatal("cannot allocate test event")
	}
	defer cfRelease(event)
	cgEventSetIntegerValueField(event, 55, cgEventDockControl)
	cgEventSetIntegerValueField(event, cgFieldGestureType, cgDockSwipe)
	enabled := false
	d := darwinDesktop{handle: func(protocol.Event) Decision {
		return Decision{CaptureSwipes: enabled}
	}}
	dock := func(axis, phase int64, want bool) {
		t.Helper()
		cgEventSetIntegerValueField(event, cgFieldSwipeAxis, axis)
		cgEventSetIntegerValueField(event, cgFieldGesturePhase, phase)
		if got := d.consumeSwipe(cgEventDockControl, event); got != want {
			t.Fatalf("axis=%d phase=%d capture=%t consumed=%t, want %t (Quartz type=%d axis=%d phase=%d mark=%x)",
				axis, phase, enabled, got, want, cgEventGetIntegerValueField(event, cgFieldGestureType),
				cgEventGetIntegerValueField(event, cgFieldSwipeAxis), cgEventGetIntegerValueField(event, cgFieldGesturePhase),
				cgEventGetIntegerValueField(event, cgFieldSourceUserData))
		}
	}
	for _, axis := range []int64{cgSwipeHorizontal, cgSwipeVertical} {
		enabled = false
		d.Wake()
		dock(axis, cgPhaseBegan, false)
		enabled = true
		d.Wake()
		dock(axis, cgPhaseEnded, false)
		dock(axis, cgPhaseBegan, true)
		dock(axis, cgPhaseChanged, true)
		if !d.consumeSwipe(cgEventGesture, event) || d.consumeSwipe(cgEventScrollWheel, event) {
			t.Fatal("swipe companion and two-finger scroll were not separated")
		}
		dock(axis, cgPhaseEnded, true)
		if d.consumeSwipe(cgEventGesture, event) {
			t.Fatal("gesture filter remained active after lift")
		}
		dock(axis, cgPhaseBegan, true)
		dock(axis, cgPhaseCancelled, true)
		dock(3, cgPhaseBegan, false) // pinch
		dock(axis, cgPhaseBegan, true)
		enabled = false
		d.Wake()
		if d.swiping || d.consumeSwipe(cgEventGesture, event) {
			t.Fatal("swipe filtering survived return to local control")
		}
		dock(axis, cgPhaseChanged, false)
	}
	enabled = true
	d.Wake()
	cgEventSetIntegerValueField(event, cgFieldSourceUserData, darwinInputMark)
	dock(cgSwipeHorizontal, cgPhaseBegan, false)
}
