// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"slices"
	"testing"
	"time"

	"seam/internal/protocol"
)

func TestWinTabForwardsModifierRelease(t *testing.T) {
	for _, vk := range []uint32{0x5b, 0x5c} {
		var got []protocol.Event
		d := winDesktop{captureKeyboard: true, handle: func(e protocol.Event) Decision {
			got = append(got, e)
			return Decision{CaptureKeyboard: true}
		}}
		for _, key := range []hookKey{
			{vk: vk, flags: 1}, {vk: 9}, {vk: 9, flags: 0x80}, {vk: vk, flags: 0x81},
		} {
			if !d.keyEvent(&key) {
				t.Fatal("Win+Tab leaked to the local desktop")
			}
		}
		super := uint16(0xefeb + vk - 0x5b)
		want := []protocol.Event{
			{Kind: protocol.KeyDown, ID: uint16(vk), Key: super, Mods: protocol.Super, Count: 1},
			{Kind: protocol.KeyDown, ID: 9, Key: 0xef09, Mods: protocol.Super, Count: 1},
			{Kind: protocol.KeyUp, ID: 9, Key: 0xef09, Mods: protocol.Super, Count: 1},
			{Kind: protocol.KeyUp, ID: uint16(vk), Key: super, Count: 1},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Win+Tab on %#x produced %+v", vk, got)
		}
	}
}

func TestWinPointerStaysAtDeparture(t *testing.T) {
	for _, start := range []protocol.Event{
		{Kind: protocol.Move, Point: protocol.Point{X: 381, Y: 0}}, // Windows mouse crossed the top edge
		{Kind: protocol.Check}, // Mac trackpad moved the shared pointer off Windows
	} {
		decision := Decision{CapturePointer: true}
		d := winDesktop{
			rect:   protocol.Rect{W: 1920, H: 1080},
			handle: func(protocol.Event) Decision { return decision },
		}
		d.decide(start)
		if !d.capturePointer || d.warpPending {
			t.Fatalf("capture on %v must leave the OS cursor in place, pending warp to %+v", start.Kind, d.warp)
		}
		decision = Decision{}
		d.decide(protocol.Event{Kind: protocol.Check})
		if d.capturePointer || d.warpPending {
			t.Fatal("releasing capture moved the cursor")
		}
		// Legacy peers can still request a specific return point.
		decision = Decision{Warp: true, Point: protocol.Point{X: 712, Y: 1}}
		d.decide(protocol.Event{Kind: protocol.Check})
		if !d.warpPending || d.warp != decision.Point {
			t.Fatalf("return crossing lost its landing position: %+v", d.warp)
		}
		decision = Decision{CapturePointer: true}
		d.decide(start)
		if d.warpPending {
			t.Fatal("queued return warp survived a new crossing")
		}
	}
}

func TestObserveLocalPointer(t *testing.T) {
	var events []protocol.Event
	consume := false
	d := winDesktop{
		rect: protocol.Rect{W: 1920, H: 1080},
		handle: func(e protocol.Event) Decision {
			events = append(events, e)
			return Decision{ObservePointer: true, Consume: consume}
		},
	}
	mouse := hookMouse{point: winPoint{x: 900, y: 600}}
	if d.mouseEvent(0x200, &mouse) || len(events) != 0 {
		t.Fatal("inactive sharing must not intercept interior movement")
	}
	d.observePointer = true
	for _, msg := range []uintptr{0x200, 0x201, 0x202} {
		if d.mouseEvent(msg, &mouse) {
			t.Fatal("observation alone suppressed a local event")
		}
	}
	if len(events) != 3 || events[0].Kind != protocol.Move || events[0].X != 900 || events[0].Y != 600 ||
		events[1].Kind != protocol.ButtonDown || events[2].Kind != protocol.ButtonUp {
		t.Fatalf("unexpected input: %+v", events)
	}
	consume = true
	if !d.mouseEvent(0x200, &mouse) {
		t.Fatal("remote drag should block physical movement")
	}
	mouse.extra = inputMark
	if d.mouseEvent(0x200, &mouse) || len(events) != 4 {
		t.Fatal("injected motion must pass through without claiming the cursor")
	}
}

func TestWindowsTouchpadScroll(t *testing.T) {
	var events []protocol.Event
	d := winDesktop{touchpad: &winTouchpad{}}
	d.handle = func(e protocol.Event) Decision {
		events = append(events, e)
		return Decision{CapturePointer: true}
	}
	now := time.Now()
	feed := func(x, y float64) {
		now = now.Add(8 * time.Millisecond)
		d.touchpadFrame([]TouchContact{{ID: 1, X: x, Y: y}, {ID: 2, X: x + 0.2, Y: y}}, now)
	}
	feed(.4, .5)
	feed(.4, .6)
	if len(events) != 0 {
		t.Fatal("local two-finger scroll should stay with Windows")
	}
	d.capturePointer = true
	feed(.4, .5)
	feed(.4, .49)
	feed(.4, .475)
	if len(events) != 1 || events[0].Kind != protocol.Wheel || events[0].Y != -120 || events[0].X != 0 {
		t.Fatalf("expected a single vertical wheel step, got %+v", events)
	}
	if !d.scroll.duplicateWheel(now) {
		t.Fatal("a promoted wheel event would double the scroll")
	}
	d.touchpadFrame(nil, now)
	d.touchpad.reverse = true
	feed(.4, .5)
	feed(.42, .5)
	if len(events) != 2 || events[1].X != 120 || events[1].Y != 0 {
		t.Fatalf("reversed horizontal scroll: %+v", events)
	}
	d.touchpadFrame(nil, now)
	feed(.4, .5)
	if d.scroll.duplicateWheel(now) {
		t.Fatal("the native wheel arrived first and should pass")
	}
	feed(.4, .6)
	if len(events) != 2 {
		t.Fatal("raw input duplicated a native scroll")
	}
	d.touchpadFrame(nil, now)
	if !d.mouseEvent(0x20a, &hookMouse{data: 120 << 16}) || len(events) != 3 || events[2].Y != 120 {
		t.Fatalf("mouse wheel regression: %+v", events)
	}
}

func TestTwoFingerScrollIgnoresPinchAndContactChanges(t *testing.T) {
	var s twoFingerScroll
	now := time.Now()
	for _, frame := range [][]TouchContact{
		{{1, .3, .5}, {2, .6, .5}},
		{{2, .65, .5}, {1, .2, .5}},
		{{1, .3, .5}, {3, .5, .6}},
		{{1, .4, .6}, {2, .6, .6}, {3, .7, .6}},
		{{1, .2, .4}, {3, .2, .4}},
	} {
		if got := s.feed(frame, now, false); got != (protocol.Point{}) {
			t.Fatalf("unexpected scroll during pinch or finger change: %v", got)
		}
		now = now.Add(time.Millisecond)
	}
}
