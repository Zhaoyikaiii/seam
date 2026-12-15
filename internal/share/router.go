// SPDX-License-Identifier: GPL-2.0-only

package share

import (
	"sync"

	"deskflow-go/internal/desktop"
	"deskflow-go/internal/protocol"
)

type peer struct {
	name  string
	rect  protocol.Rect // protected by router.mu
	queue *outbox
	seq   uint32 // protected by router.mu
}

type clipboardJob struct {
	dest *peer
	seq  uint32
}

type router struct {
	mu           sync.Mutex
	layout       Layout
	cells        map[Cell]string
	peers        map[string]*peer
	primary      protocol.Rect
	active       *peer
	pos, restore protocol.Point
	pressed      map[uint16]struct{}
	buttons      [256]bool
	buttonCount  int
	seq          uint32
	clipboard    chan clipboardJob
	onFocus      func(string)
	onPanel      func()
}

func newRouter(l Layout, primary protocol.Rect, clipboard bool) *router {
	r := &router{
		layout: l, primary: primary, peers: make(map[string]*peer),
		cells: make(map[Cell]string), pressed: make(map[uint16]struct{}),
	}
	for name, cell := range l.Screens {
		r.cells[cell] = name
	}
	if clipboard {
		r.clipboard = make(chan clipboardJob, 32)
	}
	return r
}

func (r *router) add(p *peer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.peers[p.name] != nil {
		return false
	}
	r.peers[p.name] = p
	return true
}

func (r *router) remove(p *peer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.peers, p.name)
	return r.active == p
}

func (r *router) resize(p *peer, bounds protocol.Rect) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p.rect = bounds
	if r.active == p {
		r.pos = bounds.Clamp(r.pos)
	}
}

func (r *router) requestClipboard(p *peer) {
	if r.clipboard != nil {
		select {
		case r.clipboard <- clipboardJob{p, p.seq}:
		default:
		}
	}
}

func (r *router) clipboardTarget(source *peer, seq uint32) (*peer, uint32, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if source.seq == 0 || source.seq != seq || r.peers[source.name] != source {
		return nil, 0, false
	}
	if r.active != nil && r.active != source {
		return r.active, r.active.seq, true
	}
	return nil, 0, true
}

func (r *router) restoreLocal(point protocol.Point) desktop.Decision {
	if r.active != nil {
		r.active.queue.push(protocol.Event{Kind: protocol.Leave})
	}
	r.active = nil
	if r.onFocus != nil {
		r.onFocus(r.layout.Primary)
	}
	clear(r.pressed)
	clear(r.buttons[:])
	r.buttonCount = 0
	return desktop.Decision{Warp: true, Point: point}
}

func (r *router) handle(e protocol.Event) desktop.Decision {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.active == nil {
		if e.Kind != protocol.Move || e.Held {
			return desktop.Decision{}
		}
		return r.cross(r.layout.Primary, r.primary, e.Point, true)
	}
	if e.Kind == protocol.Reset || r.peers[r.active.name] != r.active ||
		(e.Kind == protocol.KeyDown && e.Key == protocol.KeyF12 && e.Mods&(protocol.Control|protocol.Alt) == protocol.Control|protocol.Alt) {
		return r.restoreLocal(r.restore)
	}
	if e.Kind == protocol.Check {
		return desktop.Decision{Capture: true}
	}
	if r.onPanel != nil && e.Kind == protocol.KeyDown && e.Key == ' ' && e.Mods == protocol.Control|protocol.Alt {
		decision := r.restoreLocal(r.restore)
		r.onPanel()
		return decision
	}
	if e.Kind == protocol.Relative {
		p := protocol.Point{X: r.pos.X + e.X, Y: r.pos.Y + e.Y}
		if len(r.pressed) == 0 && r.buttonCount == 0 {
			previous := r.active
			decision := r.cross(previous.name, previous.rect, p, false)
			if decision.Warp || r.active != previous {
				return decision
			}
		}
		p = r.active.rect.Clamp(p)
		if p == r.pos {
			return desktop.Decision{Capture: true}
		}
		r.pos = p
		e = protocol.Event{Kind: protocol.Move, Point: p}
	}
	switch e.Kind {
	case protocol.KeyDown:
		r.pressed[e.ID] = struct{}{}
	case protocol.KeyUp:
		delete(r.pressed, e.ID)
	case protocol.ButtonDown, protocol.ButtonUp:
		if e.ID < uint16(len(r.buttons)) {
			down := e.Kind == protocol.ButtonDown
			if r.buttons[e.ID] != down {
				r.buttons[e.ID] = down
				if down {
					r.buttonCount++
				} else {
					r.buttonCount--
				}
			}
		}
	}
	if !r.active.queue.push(e) {
		return r.restoreLocal(r.restore)
	}
	return desktop.Decision{Capture: true}
}

func (r *router) cross(from string, rect protocol.Rect, point protocol.Point, local bool) desktop.Decision {
	cell := r.layout.Screens[from]
	gap := 0
	if local {
		gap = 1
	}
	edges := [...]bool{point.X < rect.X+gap, point.X >= rect.X+rect.W-gap,
		point.Y < rect.Y+gap, point.Y >= rect.Y+rect.H-gap}
	for i, edge := range edges {
		if !edge {
			continue
		}
		step := directions[i]
		name := r.cells[Cell{cell.Column + step.Column, cell.Row + step.Row}]
		if name == r.layout.Primary {
			point = across(i, rect, r.primary, point)
			return r.restoreLocal(point)
		}
		p := r.peers[name]
		if p == nil {
			continue
		}
		next := across(i, rect, p.rect, point)
		r.seq++
		if r.seq == 0 {
			r.seq++
		}
		if !p.queue.push(protocol.Event{Kind: protocol.Enter, Point: next, Seq: r.seq}) {
			continue
		}
		if r.active != nil {
			r.active.queue.push(protocol.Event{Kind: protocol.Leave})
		} else {
			inset := protocol.Rect{X: rect.X + min(4, (rect.W-1)/2), Y: rect.Y + min(4, (rect.H-1)/2), W: max(rect.W-8, 1), H: max(rect.H-8, 1)}
			r.restore = inset.Clamp(point)
		}
		p.seq, r.active, r.pos = r.seq, p, next
		if r.onFocus != nil {
			r.onFocus(p.name)
		}
		r.requestClipboard(p)
		return desktop.Decision{Capture: true}
	}
	return desktop.Decision{Capture: !local}
}

func across(edge int, from, to protocol.Rect, point protocol.Point) protocol.Point {
	point = from.Clamp(point)
	x := to.X + (point.X-from.X)*(to.W-1)/max(1, from.W-1)
	y := to.Y + (point.Y-from.Y)*(to.H-1)/max(1, from.H-1)
	switch edge {
	case 0:
		x = to.X + max(to.W-2, 0)
	case 1:
		x = to.X + min(1, to.W-1)
	case 2:
		y = to.Y + max(to.H-2, 0)
	case 3:
		y = to.Y + min(1, to.H-1)
	}
	return protocol.Point{X: x, Y: y}
}
