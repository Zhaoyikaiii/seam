// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"time"

	"seam/internal/desktop"
	"seam/internal/protocol"
)

// Only the focused screen integrates movement. No source has to guess where
// another mouse left the cursor, or wait for a round trip before taking over.
type sharedCursor struct {
	pos     protocol.Point
	known   bool
	owner   string
	last    time.Time
	moving  bool
	buttons uint32
}

// Two consecutive samples establish a continuous motion. A single nudge can
// be handed off immediately. A drag stays with its source until button-up.
const motionGap = 60 * time.Millisecond

func (c *sharedCursor) move(source string, now time.Time) bool {
	recent := now.Sub(c.last) < motionGap
	if c.owner != source && (c.buttons != 0 || (c.moving && recent)) {
		return false
	}
	c.moving = c.owner == source && recent
	c.owner, c.last = source, now
	return true
}

func (c *sharedCursor) button(source string, e protocol.Event) bool {
	if c.buttons != 0 && c.owner != source {
		return false
	}
	mask := uint32(1) << (e.ID - 1)
	if e.Kind == protocol.ButtonDown {
		c.owner = source
		c.buttons |= mask
	} else {
		c.buttons &^= mask
	}
	c.moving = false
	c.last = time.Time{}
	return true
}

func (n *Node) sharedPointerLocked(p *remotePeer) bool {
	return n.routing.Pointer.Source == RouteAny && p.pointerDeltas
}

// Report the last accepted source, not the screen receiving its events.
// Only the focused screen arbitrates shared motion, so announce changes
// from there without modifying the user's saved source preference.
func (n *Node) setActivePointerLocked(name string) {
	if n.routing.Pointer.Source != RouteAny || name == n.activePointer {
		return
	}
	n.activePointer = name
	for _, p := range n.peers {
		if p.pointerDeltas {
			p.queue.pushCtrl(codePointerOwner, []byte(name))
		}
	}
}

func (n *Node) activePointerLocked() string {
	src := n.routing.Pointer.Source
	if src == RouteAny {
		return n.activePointer
	}
	if src != RouteOff && (src == n.localName || n.peers[src] != nil) {
		return src
	}
	return ""
}

// Older peers expect absolute positions and cannot detect a return crossing.
func (n *Node) sendLegacyPointerLocked(peer *remotePeer, e protocol.Event) desktop.Decision {
	switch e.Kind {
	case protocol.Relative:
		next := protocol.Point{X: n.pointerPos.X + e.X, Y: n.pointerPos.Y + e.Y}
		if len(n.pressedKeys) == 0 && len(n.legacyButtons) == 0 && !peer.rect.Contains(next) {
			d := n.crossEdgeLocked(peer.info.Name, peer.rect, next, false)
			if d.Warp || n.pointerFocus != peer.info.Name {
				return d
			}
		}
		next = peer.rect.Clamp(next)
		if next == n.pointerPos {
			return n.decisionLocked()
		}
		n.pointerPos = next
		e.Kind, e.Point = protocol.Move, next
	case protocol.ButtonDown:
		n.legacyButtons[e.ID] = struct{}{}
	case protocol.ButtonUp:
		delete(n.legacyButtons, e.ID)
	}
	peer.queue.pushInput(codePointer, encodeEventBody(e))
	return n.decisionLocked()
}

func (n *Node) localPointerLocked(e protocol.Event) desktop.Decision {
	d := n.decisionLocked()
	switch e.Kind {
	case protocol.ButtonDown, protocol.ButtonUp:
		d.Consume = !n.cursor.button(n.localName, e)
		if !d.Consume && e.Kind == protocol.ButtonDown && n.pointerFocus != "" {
			n.setActivePointerLocked(n.localName)
		}
	case protocol.Move:
		if !n.cursor.move(n.localName, time.Now()) {
			d.Consume = true
			return d
		}
		bounds := n.device.Bounds()
		n.cursor.pos, n.cursor.known = bounds.Clamp(e.Point), true
		n.setActivePointerLocked(n.localName)
		if n.routing.Pointer.Target != RouteEdge {
			return d
		}
		if !e.Held && n.cursor.buttons == 0 {
			d = n.crossEdgeLocked(n.localName, bounds, e.Point, true)
		}
		if n.pointerFocus == "" {
			// Before the first movement, neither desktop owns the focus.
			n.pointerFocus = n.localName
			for _, p := range n.peers {
				if n.sharedPointerLocked(p) {
					p.queue.pushCtrl(codePointerStart, []byte(n.localName))
				}
			}
		}
	}
	return d
}

// Return the event for native injection and whether the local capture state
// changed. Both injection and Wake must run outside the node lock.
func (n *Node) receivePointer(p *remotePeer, e protocol.Event, keysHeld bool) (protocol.Event, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	source := p.info.Name
	c := &n.cursor
	bounds := n.device.Bounds()
	switch e.Kind {
	case protocol.Leave:
		if c.owner == source {
			*c = sharedCursor{pos: c.pos, known: c.known}
		}
		return protocol.Event{}, false
	case protocol.ButtonUp:
		// Always release a previously injected button, even after focus changed.
		c.button(source, e)
		return e, false
	case protocol.Gesture:
		// A swipe queued just before a crossing must not run on the
		// previous screen once the cursor has left it.
		if !n.routing.Gestures.Enabled || n.effectivePointerTargetLocked() != n.localName {
			return protocol.Event{}, false
		}
		return e, false
	}
	// A fixed, single-source target uses native relative injection. For
	// edge routes, even one selected mouse needs receiver-side hit testing.
	deltas := p.pointerDeltas && (n.routing.Pointer.Source == RouteAny || n.routing.Pointer.Target == RouteEdge)
	if deltas && n.effectivePointerTargetLocked() != n.localName {
		// Discard samples already in flight when the cursor crossed away.
		return protocol.Event{}, false
	}
	switch e.Kind {
	case protocol.Enter, protocol.Move:
		e.Kind, e.Point = protocol.Move, bounds.Clamp(e.Point)
		*c = sharedCursor{pos: e.Point, known: true}
		if n.activePointer == "" || !p.pointerDeltas {
			n.setActivePointerLocked(source)
		}
	case protocol.ButtonDown:
		if deltas && !c.button(source, e) {
			return protocol.Event{}, false
		}
		n.setActivePointerLocked(source)
	case protocol.Relative:
		if !deltas {
			return e, false
		}
		if e.Point == (protocol.Point{}) || !c.move(source, time.Now()) {
			return protocol.Event{}, false
		}
		n.setActivePointerLocked(source)
		if !c.known {
			// A pinned destination or live routing change need not have
			// received an Enter. Start from the OS cursor, never the center.
			if locator, ok := n.device.(desktop.PointerLocator); ok {
				c.pos, c.known = locator.PointerPosition()
			}
			if !c.known {
				return e, false
			}
		}
		next := protocol.Point{X: c.pos.X + e.X, Y: c.pos.Y + e.Y}
		if n.routing.Pointer.Target == RouteEdge && !keysHeld && c.buttons == 0 && !bounds.Contains(next) {
			n.crossEdgeLocked(n.localName, bounds, next, false)
			if n.pointerFocus != n.localName {
				return protocol.Event{}, true
			}
		}
		c.pos = bounds.Clamp(next)
		e.Kind, e.Point = protocol.Move, c.pos
	}
	return e, false
}
