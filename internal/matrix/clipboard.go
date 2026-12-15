// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"context"
	"errors"
	"time"

	"seam/internal/desktop"
	"seam/internal/protocol"
)

const (
	clipText   = 1
	clipPNG    = 2
	clipHeader = 9 // type, total byte count, offset in this transfer
	clipChunk  = 64 << 10
)

// One replaceable transfer per link. The transport is ordered, so a new
// offset-zero packet also cancels an unfinished older clipboard.
type clipboardTransfer struct {
	kind   byte
	data   []byte
	offset int
}

func (q *peerQueue) setClipboard(t *clipboardTransfer) {
	q.mu.Lock()
	if !q.closed {
		q.clip = t
	}
	q.mu.Unlock()
	if t != nil {
		q.signal()
	}
}

func (t *clipboardTransfer) remaining() int { return len(t.data) - t.offset }

func (t *clipboardTransfer) next() wireMsg {
	size := min(t.remaining(), clipChunk)
	body := make([]byte, clipHeader+size)
	body[0] = t.kind
	protocol.BE.PutUint32(body[1:], uint32(len(t.data)))
	protocol.BE.PutUint32(body[5:], uint32(t.offset))
	t.offset += copy(body[clipHeader:], t.data[t.offset:])
	return wireMsg{codeClipChunk, body}
}

// A change to the user's sharing preference or a newer local copy
// invalidates a remote transfer that started earlier.
type clipboardStamp struct {
	session, local uint64
}

type clipboardReceiver struct {
	stamp clipboardStamp
	kind  byte
	data  []byte
}

func (r *clipboardReceiver) push(body []byte, stamp clipboardStamp) (desktop.ClipboardContent, bool) {
	var c desktop.ClipboardContent
	if len(body) <= clipHeader || len(body) > clipHeader+clipChunk {
		*r = clipboardReceiver{}
		return c, false
	}
	kind := body[0]
	total, offset := int(protocol.BE.Uint32(body[1:])), int(protocol.BE.Uint32(body[5:]))
	part := body[clipHeader:]
	limit := 0
	switch kind {
	case clipText:
		limit = protocol.MaxText
	case clipPNG:
		limit = desktop.MaxClipboardPNG
	}
	if total <= 0 || total > limit || offset < 0 || offset > total-len(part) {
		*r = clipboardReceiver{}
		return c, false
	}
	if offset == 0 {
		*r = clipboardReceiver{stamp: stamp, kind: kind, data: make([]byte, 0, total)}
	}
	if r.stamp != stamp || kind != r.kind || cap(r.data) != total || len(r.data) != offset {
		*r = clipboardReceiver{}
		return c, false
	}
	r.data = append(r.data, part...)
	if len(r.data) != total {
		return c, false
	}
	if kind == clipPNG {
		c.PNG = r.data
	} else {
		c.Text = string(r.data)
	}
	*r = clipboardReceiver{}
	return c, c.Valid()
}

type clipboardUpdate struct {
	stamp   clipboardStamp
	content desktop.ClipboardContent
}

type clipboardLink struct {
	remote   bool // protected by Node.mu, as is stamp
	stamp    clipboardStamp
	incoming chan clipboardUpdate
	edge     chan struct{}
	reset    chan struct{}
}

func newClipboardLink() *clipboardLink {
	return &clipboardLink{incoming: make(chan clipboardUpdate, 1), edge: make(chan struct{}, 1), reset: make(chan struct{}, 1)}
}

func (p *remotePeer) advertiseClipboard(enabled bool) {
	var flag byte
	if enabled {
		flag = 1
	}
	p.queue.pushCtrl(codeClipState, []byte{flag})
}

func (p *remotePeer) resetClipboard() {
	p.clip.stamp.session++
	p.queue.setClipboard(nil)
	select {
	case p.clip.reset <- struct{}{}:
	default:
	}
}

func (n *Node) receiveClipboard(p *remotePeer, rx *clipboardReceiver, body []byte) {
	n.mu.Lock()
	active, stamp := n.clipboard && p.clip.remote, p.clip.stamp
	n.mu.Unlock()
	if !active {
		*rx = clipboardReceiver{}
		return
	}
	c, ready := rx.push(body, stamp)
	if !ready {
		return
	}
	// Single producer. Never wait for a native clipboard lock in readLoop.
	select {
	case <-p.clip.incoming:
	default:
	}
	p.clip.incoming <- clipboardUpdate{stamp, c}
}

const clipPoll = 100 * time.Millisecond

// Native calls and image conversion run off the input and transport loops.
// With multiple peers the edge still identifies the intended destination;
// never broadcast the local clipboard to every connected device.
func (n *Node) clipboardLoop(ctx context.Context, p *remotePeer, d desktop.SharedClipboard) {
	ticker := time.NewTicker(clipPoll)
	defer ticker.Stop()
	link := p.clip
	var session, version uint64
	var synced, automatic bool
	for {
		var edge, received bool
		var update clipboardUpdate
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-link.reset:
		case <-link.edge:
			edge = true
		case update = <-link.incoming:
			received = true
		}
		n.mu.Lock()
		active := n.clipboard && link.remote
		stamp := link.stamp
		single := len(n.peers) == 1
		n.mu.Unlock()
		if !active || ctx.Err() != nil {
			continue
		}
		if session != stamp.session || automatic != single {
			session, automatic = stamp.session, single
			// Establish a baseline without sending history at connect.
			version = d.ClipboardVersion()
			synced = false
		}
		if received && update.stamp == stamp {
			v, err := d.WriteContent(update.content, version)
			if err == nil {
				version, synced = v, true
				continue
			}
			if !errors.Is(err, desktop.ErrClipboardChanged) {
				n.logger.Printf("clipboard write failed: %v", err)
			}
		}
		if !single && !edge {
			continue
		}
		current := d.ClipboardVersion()
		if current == version && (!edge || synced) {
			continue
		}
		n.mu.Lock()
		link.stamp.local++
		p.queue.setClipboard(nil)
		n.mu.Unlock()
		content, err := d.ReadContent()
		if err != nil && !errors.Is(err, desktop.ErrNoText) {
			// A busy clipboard may still be in the middle of a copy.
			continue
		}
		if ctx.Err() != nil || d.ClipboardVersion() != current {
			continue
		}
		version, synced = current, true
		if err != nil || !content.Valid() {
			continue
		}
		t := &clipboardTransfer{kind: clipPNG, data: content.PNG}
		if content.PNG == nil {
			t.kind, t.data = clipText, []byte(content.Text)
		}
		n.mu.Lock()
		if n.clipboard && link.remote && link.stamp.session == session && (edge || len(n.peers) == 1) {
			p.queue.setClipboard(t)
		}
		n.mu.Unlock()
	}
}
