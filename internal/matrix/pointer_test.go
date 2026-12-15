// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"context"
	"net"
	"testing"
	"time"

	"seam/internal/protocol"
	"seam/internal/share"
)

func TestSharedPointerHandoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	layout := share.Layout{
		Primary: "win",
		Screens: map[string]share.Cell{"win": {}, "mac": {Column: 1}},
	}
	winDev, macDev := newFakeDesktop(), newFakeDesktop()
	newNode := func(name string, dev *fakeDesktop) *Node {
		r := DefaultRouting(name, "")
		r.Audio.Enabled = false
		return NewNode(Options{LocalName: name, Device: dev, Layout: layout, Routing: r, AudioEngine: &fakeAudio{}})
	}
	win, mac := newNode("win", winDev), newNode("mac", macDev)
	a, b := net.Pipe()
	done := make(chan error, 2)
	go func() { done <- win.runPeerSession(ctx, a, true, DialCallbacks{}) }()
	go func() { done <- mac.runPeerSession(ctx, b, false, DialCallbacks{}) }()
	defer func() {
		cancel()
		for range 2 {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	}()
	wait := func(condition func() bool) {
		t.Helper()
		for !condition() {
			if ctx.Err() != nil {
				t.Fatalf("sync timeout: win=%+v mac=%+v", win.Snapshot(), mac.Snapshot())
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait(func() bool { return win.Snapshot().Peers["mac"].Connected && mac.Snapshot().Peers["win"].Connected })
	wait(func() bool {
		return win.Snapshot().Peers["mac"].RTTMillis > 0 && mac.Snapshot().Peers["win"].RTTMillis > 0
	})
	assertSource := func(want string) {
		t.Helper()
		wait(func() bool { return win.Snapshot().ActivePointer == want && mac.Snapshot().ActivePointer == want })
	}
	assertSource("")

	physical := func(n *Node, x, y int) {
		t.Helper()
		if d := n.handleInput(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: x, Y: y}}); d.Consume {
			t.Fatal("local movement unexpectedly suppressed")
		}
	}
	delta := func(n *Node, dx, dy int) {
		t.Helper()
		if d := n.handleInput(protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: dx, Y: dy}}); !d.CapturePointer {
			t.Fatal("remote pointer was not captured")
		}
	}
	expect := func(d *fakeDesktop, x, y int) {
		t.Helper()
		got := waitEvent(t, ctx, d.injected, func(e protocol.Event) bool { return e.Kind == protocol.Move })
		if got.X != x || got.Y != y {
			t.Fatalf("injected (%d, %d), want (%d, %d)", got.X, got.Y, x, y)
		}
	}

	// The first physical movement selects a screen even before an edge crossing.
	physical(win, 310, 470)
	wait(func() bool { return mac.Snapshot().KeyboardFocus == "win" })
	assertSource("win")
	delta(mac, 9, -7)
	expect(winDev, 319, 463)
	assertSource("mac")

	// Changing mice on the Mac must not jump back to the edge at (1, 500).
	physical(win, 1919, 500)
	expect(macDev, 1, 500)
	assertSource("win")
	win.handleInput(protocol.Event{Kind: protocol.Wheel, Point: protocol.Point{X: 120, Y: -240}})
	scroll := waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool { return e.Kind == protocol.Wheel })
	if scroll.X != 120 || scroll.Y != -240 {
		t.Fatalf("touchpad scroll changed in transit: %v", scroll)
	}
	assertSource("win")
	physical(mac, 900, 600)
	assertSource("mac")
	delta(win, 10, 0)
	expect(macDev, 910, 600)
	assertSource("win")
	// A Windows drag must reach the Mac in order, including the release.
	// The other trackpad cannot move the selection during the drag.
	win.handleInput(protocol.Event{Kind: protocol.ButtonDown, ID: 1})
	delta(win, 18, -5)
	if e := waitEvent(t, ctx, macDev.injected, func(protocol.Event) bool { return true }); e.Kind != protocol.ButtonDown || e.ID != 1 {
		t.Fatalf("drag started without a left press: %+v", e)
	}
	expect(macDev, 928, 595)
	if d := mac.handleInput(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 100, Y: 300}}); !d.Consume {
		t.Fatal("local pointer interrupted a remote drag")
	}
	win.handleInput(protocol.Event{Kind: protocol.ButtonUp, ID: 1})
	waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool { return e.Kind == protocol.ButtonUp && e.ID == 1 })
	physical(mac, 4, 610)
	delta(win, -10, 0)
	expect(winDev, 1918, 610)
	assertSource("win")
	if win.Snapshot().KeyboardFocus != "win" || mac.Snapshot().KeyboardFocus != "win" {
		t.Fatal("keyboard did not follow the return crossing")
	}
	physical(win, 100, 200)
	delta(mac, -3, 6)
	expect(winDev, 97, 206)
	assertSource("mac")
}

func TestSharedCursorMotionAndDrag(t *testing.T) {
	var c sharedCursor
	now := time.Now()
	if !c.move("win", now) || !c.move("win", now.Add(time.Millisecond)) {
		t.Fatal("continuous local motion blocked")
	}
	if c.move("mac", now.Add(2*time.Millisecond)) {
		t.Fatal("another device interrupted continuous motion")
	}
	if !c.move("mac", now.Add(motionGap+time.Millisecond)) {
		t.Fatal("movement did not take over after idle")
	}
	down := protocol.Event{Kind: protocol.ButtonDown, ID: 1}
	up := protocol.Event{Kind: protocol.ButtonUp, ID: 1}
	if !c.button("mac", down) || c.button("win", down) || c.button("win", up) || c.move("win", now.Add(time.Second)) {
		t.Fatal("drag ownership was not preserved")
	}
	if !c.button("mac", up) || !c.move("win", now.Add(time.Second)) {
		t.Fatal("release did not allow handoff")
	}
}

func TestPointerPinnedWithoutEnterAndLateInput(t *testing.T) {
	dev := newFakeDesktop()
	route := DefaultRouting("win", "mac")
	route.Pointer.Target = "win"
	node := NewNode(Options{LocalName: "win", Device: dev, Routing: route, AudioEngine: &fakeAudio{}})
	peer := &remotePeer{info: PeerInfo{Name: "mac"}, pointerDeltas: true, rect: dev.bounds, queue: newPeerQueue()}
	node.peers["mac"] = peer
	delta := protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: 11, Y: -3}}
	if e, wake := node.receivePointer(peer, delta, false); wake || e.Kind != protocol.Move || e.X != 337 || e.Y != 242 {
		t.Fatalf("expected delta from the OS cursor, got %+v", e)
	}
	node.routing.Pointer.Target = "mac"
	if e, wake := node.receivePointer(peer, delta, false); wake || e.Kind != 0 {
		t.Fatalf("late delta moved the inactive screen: %+v", e)
	}
	swipe := protocol.Event{Kind: protocol.Gesture, Key: protocol.GestureActionMissionControl}
	if e, wake := node.receivePointer(peer, swipe, false); wake || e.Kind != 0 {
		t.Fatal("late swipe ran on the inactive screen")
	}
	node.routing.Pointer.Target = "win"
	if e, _ := node.receivePointer(peer, swipe, false); e != swipe {
		t.Fatal("valid swipe did not reach the focused screen")
	}
}

func TestGestureFollowsScreenWithoutMovingPointer(t *testing.T) {
	dev := newFakeDesktop()
	r := DefaultRouting("mac", "win")
	r.Audio.Enabled = false
	n := NewNode(Options{LocalName: "mac", Device: dev, Routing: r, AudioEngine: &fakeAudio{}})
	p := &remotePeer{info: PeerInfo{Name: "win"}, pointerDeltas: true, rect: dev.bounds, queue: newPeerQueue()}
	n.peers["win"] = p
	swipe := protocol.Event{Kind: protocol.Gesture, Key: protocol.GestureSwipeLeft3, Local: true}

	// Before movement and when the peer controls this screen, leave
	// local swipes to the OS while Handle Local is off.
	n.handleInput(swipe)
	n.activePointer = "win"
	n.handleInput(swipe)
	if batch, _ := p.queue.popBatch(2); len(batch) != 0 {
		t.Fatal("local swipe was forwarded to the mouse owner")
	}
	n.routing.Gestures.HandleLocal = true
	n.handleInput(swipe)
	select {
	case e := <-dev.injected:
		if e.Kind != protocol.Gesture || e.Key != protocol.GestureActionSpaceNext {
			t.Fatalf("unexpected local action: %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("local screen did not receive the mapped gesture")
	}
	n.routing.Pointer = PointerRoute{Source: "mac", Target: "win"}
	n.handleInput(swipe)
	if batch, _ := p.queue.popBatch(2); len(batch) != 1 || batch[0].code != codePointer {
		t.Fatal("gesture did not follow the pinned screen")
	}
	n.routing.Gestures.Enabled = false
	n.handleInput(swipe)
	if batch, _ := p.queue.popBatch(2); len(batch) != 0 {
		t.Fatal("disabled gesture was forwarded")
	}
	scroll := protocol.Event{Kind: protocol.Wheel, Point: protocol.Point{Y: -120}}
	n.handleInput(scroll)
	batch, _ := p.queue.popBatch(2)
	if len(batch) != 1 {
		t.Fatal("disabling swipes also disabled two-finger scrolling")
	}
	if got, err := decodeEventBody(batch[0].body); err != nil || got != scroll {
		t.Fatalf("unexpected wheel event: %+v, %v", got, err)
	}
}

func TestSwipeCaptureFollowsRemoteSession(t *testing.T) {
	d := newFakeDesktop()
	r := DefaultRouting("win", "mac")
	r.Audio.Enabled = false
	n := NewNode(Options{LocalName: "win", Device: d, Routing: r, AudioEngine: &fakeAudio{}})
	n.peers["mac"] = &remotePeer{info: PeerInfo{Name: "mac"}, pointerDeltas: true, rect: d.bounds, queue: newPeerQueue()}
	check := func(want bool) {
		t.Helper()
		if got := n.handleInput(protocol.Event{Kind: protocol.Check}).CaptureSwipes; got != want {
			t.Fatalf("exclusive swipes=%t, want %t for %+v", got, want, n.Snapshot())
		}
	}
	check(false)
	n.pointerFocus = "mac"
	check(true)
	n.routing.Gestures.Enabled = false
	check(false)
	if !n.decisionLocked().PointerActive() {
		t.Fatal("disabling swipes interrupted pointer and scroll forwarding")
	}
	n.routing.Gestures.Enabled = true
	n.routing.Keyboard.Target = "win"
	check(false)
	n.routing.Keyboard.Target = RouteFollow
	check(true)
	n.pointerFocus = "win"
	check(false)
	n.pointerFocus = "mac"
	delete(n.peers, "mac")
	check(false)
}
