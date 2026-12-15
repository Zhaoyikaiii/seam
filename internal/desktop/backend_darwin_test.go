// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"errors"
	"runtime"
	"slices"
	"testing"
	"time"

	"seam/internal/protocol"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

func TestMacAccessibilityRevoked(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	trust, run := axIsProcessTrusted, cfRunLoopRunInMode
	associate, show := cgAssociateMouseCursor, cgDisplayShowCursor
	t.Cleanup(func() {
		axIsProcessTrusted, cfRunLoopRunInMode = trust, run
		cgAssociateMouseCursor, cgDisplayShowCursor = associate, show
	})
	var loops, shown, attached int
	cfRunLoopRunInMode = func(mode uintptr, seconds float64, once bool) int32 {
		if mode == 0 || seconds <= 0 || seconds > 1 || once || loops > 1 {
			t.Fatal("capture loop did not check Accessibility while idle")
		}
		loops++
		return 3
	}
	axIsProcessTrusted = func() bool { return loops < 2 }
	cgAssociateMouseCursor = func(on uint32) int32 { attached += int(on); return 0 }
	cgDisplayShowCursor = func(uint32) int32 { shown++; return 0 }
	d := darwinDesktop{
		capturePointer: true, captureKeyboard: true, captureSwipes: true, swiping: true,
		cursorDetached: true, cursorHidden: true, injectedButtons: 1,
		handle: func(protocol.Event) Decision {
			t.Fatal("permission loss must not overwrite routing preferences")
			return Decision{}
		},
	}
	if err := d.runCaptureLoop(t.Context()); !errors.Is(err, ErrAccessibility) {
		t.Fatalf("capture: %v", err)
	}
	d.Wake()
	if d.capturePointer || d.captureKeyboard || d.captureSwipes || d.swiping || d.injectedButtons != 0 || attached != 1 || shown != 1 {
		t.Fatalf("lost control after permission change: attached=%d shown=%d", attached, shown)
	}
	if err := d.Inject(protocol.Event{Kind: protocol.Move}); !errors.Is(err, ErrAccessibility) {
		t.Fatalf("late input accepted: %v", err)
	}
	if _, err := Open(false); !errors.Is(err, ErrAccessibility) {
		t.Fatalf("re-open without permission: %v", err)
	}
}

func TestMacReceivesWindowsDoubleClick(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY); err != nil {
		t.Fatal(err)
	}
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	appEvent := objc.ID(objc.GetClass("NSEvent"))
	// Inspect the event AppKit would receive without posting a real click.
	oldPost, oldLocation := cgEventPost, cgEventGetLocation
	t.Cleanup(func() { cgEventPost, cgEventGetLocation = oldPost, oldLocation })
	cursor := cgPoint{120, 300}
	cgEventGetLocation = func(uintptr) cgPoint { return cursor }
	var counts []int64
	cgEventPost = func(_ uint32, event uintptr) {
		native := appEvent.Send(objc.RegisterName("eventWithCGEvent:"), event)
		counts = append(counts, objc.Send[int64](native, objc.RegisterName("clickCount")))
	}
	var d darwinDesktop
	click := func(id uint16) {
		t.Helper()
		for _, kind := range []protocol.Kind{protocol.ButtonDown, protocol.ButtonUp} {
			if err := d.Inject(protocol.Event{Kind: kind, ID: id}); err != nil {
				t.Fatal(err)
			}
		}
	}
	click(1)
	cursor.X++
	click(1)
	click(1)
	cursor.Y += 40
	click(1)
	click(3)
	click(1)
	d.handle = func(protocol.Event) Decision { return Decision{ObservePointer: true} }
	local := cgEventCreateMouseEvent(0, cgEventLeftMouseDown, cursor, 0)
	if local == 0 {
		t.Fatal("cannot create a local click")
	}
	defer cfRelease(local)
	d.handleTap(0, cgEventLeftMouseDown, local)
	click(1)
	if want := []int64{1, 1, 2, 2, 3, 3, 1, 1, 1, 1, 1, 1, 1, 1}; !slices.Equal(counts, want) {
		t.Fatalf("AppKit clickCount = %v, want %v", counts, want)
	}
	t.Logf("AppKit clickCount = %v", counts)
}

func TestMacReceivesWindowsDrag(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(cg)
	var eventType func(uintptr) uint32
	purego.RegisterLibFunc(&eventType, cg, "CGEventGetType")
	// Inspect the real Quartz events without moving the user's cursor.
	oldPost, oldLocation, oldWarp := cgEventPost, cgEventGetLocation, cgWarpMouseCursorPosition
	t.Cleanup(func() { cgEventPost, cgEventGetLocation, cgWarpMouseCursorPosition = oldPost, oldLocation, oldWarp })
	var cursor cgPoint
	cgEventGetLocation = func(uintptr) cgPoint { return cursor }
	cgWarpMouseCursorPosition = func(p cgPoint) int32 { cursor = p; return 0 }
	type sample struct {
		kind           uint32
		button, dx, dy int64
	}
	var got []sample
	cgEventPost = func(_ uint32, ev uintptr) {
		field := func(key uint32) int64 { return cgEventGetIntegerValueField(ev, key) }
		s := sample{kind: eventType(ev), button: field(cgFieldMouseButtonNumber)}
		if s.kind == cgEventLeftMouseDragged || s.kind == cgEventRightMouseDragged || s.kind == cgEventOtherMouseDragged {
			s.dx, s.dy = field(cgFieldMouseDeltaX), field(cgFieldMouseDeltaY)
		}
		got = append(got, s)
	}
	for _, tc := range []struct {
		id             uint16
		button         int64
		down, drag, up uint32
	}{
		{1, 0, cgEventLeftMouseDown, cgEventLeftMouseDragged, cgEventLeftMouseUp},
		{3, 1, cgEventRightMouseDown, cgEventRightMouseDragged, cgEventRightMouseUp},
		{2, 2, cgEventOtherMouseDown, cgEventOtherMouseDragged, cgEventOtherMouseUp},
		{4, 3, cgEventOtherMouseDown, cgEventOtherMouseDragged, cgEventOtherMouseUp},
	} {
		cursor = cgPoint{100, 200}
		got = nil
		d := darwinDesktop{rect: protocol.Rect{W: 800, H: 600}}
		for _, e := range []protocol.Event{
			{Kind: protocol.ButtonDown, ID: tc.id},
			{Kind: protocol.Move, Point: protocol.Point{X: 125, Y: 180}},
			{Kind: protocol.Relative, Point: protocol.Point{X: -7, Y: 3}},
			{Kind: protocol.ButtonUp, ID: tc.id},
			{Kind: protocol.Move, Point: protocol.Point{X: 150, Y: 145}},
		} {
			if err := d.Inject(e); err != nil {
				t.Fatal(err)
			}
		}
		want := []sample{{tc.down, tc.button, 0, 0}, {tc.drag, tc.button, 25, -20},
			{tc.drag, tc.button, -7, 3}, {tc.up, tc.button, 0, 0}, {kind: cgEventMouseMoved}}
		if !slices.Equal(got, want) {
			t.Fatalf("button %d: got %v, want %v", tc.id, got, want)
		}
	}
}

func TestMacClickSequenceExpires(t *testing.T) {
	var seq macClickSequence
	p := protocol.Point{X: 40, Y: 60}
	now := time.Now()
	click := func(want int64) {
		t.Helper()
		for _, down := range []bool{true, false} {
			if got := seq.buttonEvent(1, down, p, now); got != want {
				t.Fatalf("down=%v count=%d, want %d", down, got, want)
			}
		}
	}
	click(1)
	now = now.Add(time.Minute)
	click(1)
	click(2)
	seq.moved(protocol.Point{X: 160, Y: 60})
	seq.moved(p)
	click(1)
	seq.buttonEvent(1, true, p, now)
	seq.moved(protocol.Point{X: 40, Y: 80})
	seq.buttonEvent(1, false, p, now)
	click(1)
}

func TestWinTabReleasesMacAppSwitcher(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY)
	if err != nil {
		t.Fatal(err)
	}
	defer purego.Dlclose(cg)
	var eventType func(uintptr) uint32
	purego.RegisterLibFunc(&eventType, cg, "CGEventGetType")
	oldPost := cgEventPost
	t.Cleanup(func() { cgEventPost = oldPost })
	type keyEvent struct {
		kind uint32
		code int64
		mods uint16
	}
	for super, command := range map[uint16]int64{0xefeb: 0x37, 0xefec: 0x36} {
		var got []keyEvent
		cgEventPost = func(_ uint32, ev uintptr) {
			got = append(got, keyEvent{eventType(ev), cgEventGetIntegerValueField(ev, cgFieldKeyboardKeycode), macFlagsToMods(cgEventGetFlags(ev))})
		}
		var d darwinDesktop
		for _, e := range []protocol.Event{
			{Kind: protocol.KeyDown, Key: super, Mods: protocol.Super},
			{Kind: protocol.KeyDown, Key: 0xef09, Mods: protocol.Super},
			{Kind: protocol.KeyUp, Key: 0xef09, Mods: protocol.Super},
			{Kind: protocol.KeyDown, Key: 0xef09, Mods: protocol.Super},
			{Kind: protocol.KeyUp, Key: 0xef09, Mods: protocol.Super},
			{Kind: protocol.KeyUp, Key: super},
		} {
			if err := d.Inject(e); err != nil {
				t.Fatal(err)
			}
		}
		want := []keyEvent{
			{cgEventFlagsChanged, command, protocol.Super},
			{cgEventKeyDown, 0x30, protocol.Super}, {cgEventKeyUp, 0x30, protocol.Super},
			{cgEventKeyDown, 0x30, protocol.Super}, {cgEventKeyUp, 0x30, protocol.Super},
			{cgEventFlagsChanged, command, 0},
		}
		if !slices.Equal(got, want) {
			t.Fatalf("Win key %#x: got %+v, want %+v", super, got, want)
		}
	}
}

func TestMacLocalWindowsShortcuts(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	cfg := MacShortcuts{Enabled: true, WinTap: WinTapMissionControl}
	d := darwinDesktop{handle: func(e protocol.Event) Decision {
		return Decision{MacShortcuts: cfg, Consume: e.Key == 's'}
	}}
	d.Wake()
	oldTapPost := cgEventTapPostEvent
	t.Cleanup(func() { cgEventTapPostEvent = oldTapPost })
	type sample struct{ code, mods uint16 }
	var got []sample
	record := func(ev uintptr) {
		code := uint16(cgEventGetIntegerValueField(ev, cgFieldKeyboardKeycode))
		got = append(got, sample{code, macFlagsToMods(cgEventGetFlags(ev))})
	}
	cgEventTapPostEvent = func(proxy, ev uintptr) {
		if proxy != 42 {
			t.Fatal("lost event tap proxy")
		}
		record(ev)
	}
	press := func(kind uint32, code, mods uint16, marked bool) {
		t.Helper()
		ev := cgEventCreateKeyboardEvent(0, code, kind != cgEventKeyUp && (kind != cgEventFlagsChanged || mods != 0))
		if ev == 0 {
			t.Fatal("failed to construct a key event")
		}
		defer cfRelease(ev)
		cgEventSetFlags(ev, modsToMacFlags(mods))
		if marked {
			cgEventSetIntegerValueField(ev, cgFieldSourceUserData, darwinInputMark)
		}
		if !d.handleTap(42, kind, ev) {
			record(ev)
		}
	}
	press(cgEventKeyDown, 0x08, protocol.Control, false) // local Ctrl+C
	press(cgEventKeyUp, 0x08, protocol.Control, false)
	press(cgEventKeyDown, 0x09, protocol.Control, true)  // remote input bypasses the local map
	press(cgEventKeyDown, 0x01, protocol.Control, false) // consumed by Seam
	press(cgEventFlagsChanged, 0x3a, protocol.Alt, false)
	press(cgEventKeyDown, 0x30, protocol.Alt, false)
	press(cgEventKeyUp, 0x30, protocol.Alt, false)
	press(cgEventFlagsChanged, 0x3a, 0, false)
	press(cgEventFlagsChanged, 0x37, protocol.Super, false)
	press(cgEventFlagsChanged, 0x37, 0, false)
	want := []sample{
		{0x08, protocol.Super}, {0x08, protocol.Super}, {0x09, protocol.Control},
		{0x3a, protocol.Alt}, {0x37, protocol.Super}, {0x30, protocol.Super}, {0x30, protocol.Super},
		{0x37, 0}, {0x3a, 0}, {0x37, protocol.Super}, {0x37, 0}, {0x7e, protocol.Control}, {0x7e, 0},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("local events %+v, want %+v", got, want)
	}
}

func TestMacTrackpadDuringRemoteControl(t *testing.T) {
	oldCreate, oldRelease, oldLocation := cgEventCreate, cfRelease, cgEventGetLocation
	oldField, oldWarp := cgEventGetIntegerValueField, cgWarpMouseCursorPosition
	oldHide, oldShow, oldAssociate := cgDisplayHideCursor, cgDisplayShowCursor, cgAssociateMouseCursor
	t.Cleanup(func() {
		cgEventCreate, cfRelease, cgEventGetLocation = oldCreate, oldRelease, oldLocation
		cgEventGetIntegerValueField, cgWarpMouseCursorPosition = oldField, oldWarp
		cgDisplayHideCursor, cgDisplayShowCursor, cgAssociateMouseCursor = oldHide, oldShow, oldAssociate
	})
	anchor := cgPoint{900, 600}
	cursor := anchor
	var hidden, shown, warps, reconnects int
	var marked bool
	cgEventCreate = func(uintptr) uintptr { return 1 }
	cfRelease = func(uintptr) {}
	cgEventGetLocation = func(uintptr) cgPoint { return cursor }
	cgEventGetIntegerValueField = func(_ uintptr, field uint32) int64 {
		switch field {
		case cgFieldSourceUserData:
			if marked {
				return darwinInputMark
			}
		case cgFieldMouseDeltaX:
			return 10
		case cgFieldMouseDeltaY:
			return -5
		}
		return 0
	}
	cgWarpMouseCursorPosition = func(p cgPoint) int32 { cursor = p; warps++; return 0 }
	cgDisplayHideCursor = func(uint32) int32 { hidden++; return 0 }
	cgDisplayShowCursor = func(uint32) int32 { shown++; return 0 }
	cgAssociateMouseCursor = func(on uint32) int32 {
		if on != 0 {
			reconnects++
			return 0
		}
		return 1 // The background app could not detach the hardware.
	}
	remote := true
	var moves []protocol.Event
	d := darwinDesktop{rect: protocol.Rect{W: 1920, H: 1080}, handle: func(e protocol.Event) Decision {
		if e.Kind != protocol.Check {
			moves = append(moves, e)
		}
		return Decision{CapturePointer: remote, ObservePointer: !remote}
	}}
	d.Wake()
	d.Wake()
	cursor = cgPoint{910, 595}
	if !d.handleTap(0, cgEventMouseMoved, 2) || cursor != anchor || warps != 1 {
		t.Fatalf("trackpad moved both cursors: local=%v warps=%d", cursor, warps)
	}
	if len(moves) != 1 || moves[0].Kind != protocol.Relative || moves[0].X != 10 || moves[0].Y != -5 {
		t.Fatalf("expected one unmodified remote delta: %+v", moves)
	}
	marked = true
	for _, kind := range []uint32{cgEventMouseMoved, cgEventLeftMouseDragged, cgEventRightMouseDragged, cgEventOtherMouseDragged} {
		if !d.handleTap(0, kind, 3) || len(moves) != 1 {
			t.Fatalf("late synthetic motion %d crossed the focus change", kind)
		}
	}
	if d.handleTap(0, cgEventLeftMouseUp, 3) {
		t.Fatal("button release blocked after crossing")
	}
	if err := d.Inject(protocol.Event{Kind: protocol.Move}); err != nil || warps != 1 {
		t.Fatal("late injection moved the inactive cursor")
	}
	remote, marked = false, false
	d.Wake()
	d.Wake()
	cursor = cgPoint{500, 200}
	if d.handleTap(0, cgEventMouseMoved, 4) || cursor.X != 500 || len(moves) != 2 || moves[1].Kind != protocol.Move {
		t.Fatal("local control did not resume")
	}
	if hidden != 1 || shown != 1 || reconnects != 0 {
		t.Fatalf("unbalanced cursor state: hide=%d show=%d reconnect=%d", hidden, shown, reconnects)
	}
}

func TestMacScrollEventAxes(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	oldPost := cgEventPost
	t.Cleanup(func() { cgEventPost = oldPost })
	var got []protocol.Point
	cgEventPost = func(_ uint32, e uintptr) {
		got = append(got, protocol.Point{
			X: int(cgEventGetIntegerValueField(e, cgFieldScrollDeltaAxis2)),
			Y: int(cgEventGetIntegerValueField(e, cgFieldScrollDeltaAxis1)),
		})
	}
	var d darwinDesktop
	for i, want := range []protocol.Point{{Y: -1}, {Y: 2}, {X: 1}, {X: -2, Y: 3}} {
		e := protocol.Event{Kind: protocol.Wheel, Point: protocol.Point{X: want.X * 120, Y: want.Y * 120}}
		if err := d.Inject(e); err != nil {
			t.Fatal(err)
		}
		if len(got) != i+1 || got[i] != want {
			t.Fatalf("scroll input %v created the wrong native event: %v", want, got)
		}
	}
}
