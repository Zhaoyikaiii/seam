// SPDX-License-Identifier: GPL-2.0-only

package share

import (
	"sync"

	"deskflow-go/internal/protocol"
)

const queueSize = 256

type clipboardUpdate struct {
	text  string
	seq   uint32
	valid bool
}

type outbox struct {
	mu         sync.Mutex
	events     [queueSize]protocol.Event
	head, size int
	clipboard  clipboardUpdate
	ack        bool
	closed     bool
	ready      chan struct{}
}

func newOutbox() *outbox { return &outbox{ready: make(chan struct{}, 1)} }

func (q *outbox) signal() {
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *outbox) push(e protocol.Event) bool {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	if e.Kind == protocol.Move && q.size > 0 {
		last := (q.head + q.size - 1) % len(q.events)
		if q.events[last].Kind == protocol.Move {
			q.events[last] = e
			q.mu.Unlock()
			return true
		}
	}
	if q.size == len(q.events) {
		q.closed = true
		q.mu.Unlock()
		q.signal()
		return false
	}
	q.events[(q.head+q.size)%len(q.events)] = e
	q.size++
	q.mu.Unlock()
	q.signal()
	return true
}

func (q *outbox) update(c clipboardUpdate) {
	q.mu.Lock()
	q.clipboard = c
	q.mu.Unlock()
	q.signal()
}

func (q *outbox) acknowledge() {
	q.mu.Lock()
	q.ack = true
	q.mu.Unlock()
	q.signal()
}

func (q *outbox) pop(dst []protocol.Event) (int, clipboardUpdate, bool, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return 0, clipboardUpdate{}, false, false
	}
	n := min(len(dst), q.size)
	i := copy(dst[:n], q.events[q.head:q.head+min(n, len(q.events)-q.head)])
	copy(dst[i:n], q.events[:n-i])
	q.head = (q.head + n) % len(q.events)
	q.size -= n
	clipboard, ack := q.clipboard, q.ack
	q.clipboard, q.ack = clipboardUpdate{}, false
	return n, clipboard, ack, true
}

func (q *outbox) close() {
	q.mu.Lock()
	q.closed = true
	q.mu.Unlock()
	q.signal()
}
