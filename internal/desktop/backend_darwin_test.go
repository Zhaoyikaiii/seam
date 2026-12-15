// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"slices"
	"testing"

	"seam/internal/protocol"

	"github.com/ebitengine/purego"
)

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
	if !d.handleTap(cgEventMouseMoved, 2) || cursor != anchor || warps != 1 {
		t.Fatalf("trackpad moved both cursors: local=%v warps=%d", cursor, warps)
	}
	if len(moves) != 1 || moves[0].Kind != protocol.Relative || moves[0].X != 10 || moves[0].Y != -5 {
		t.Fatalf("expected one unmodified remote delta: %+v", moves)
	}
	marked = true
	if !d.handleTap(cgEventMouseMoved, 3) || len(moves) != 1 {
		t.Fatal("late synthetic motion crossed the focus change")
	}
	if err := d.Inject(protocol.Event{Kind: protocol.Move}); err != nil || warps != 1 {
		t.Fatal("late injection moved the inactive cursor")
	}
	remote, marked = false, false
	d.Wake()
	d.Wake()
	cursor = cgPoint{500, 200}
	if d.handleTap(cgEventMouseMoved, 4) || cursor.X != 500 || len(moves) != 2 || moves[1].Kind != protocol.Move {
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
