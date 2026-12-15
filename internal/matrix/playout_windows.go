// SPDX-License-Identifier: GPL-2.0-only

package matrix

import "encoding/binary"

type lanPacket struct {
	seq  int
	data []byte
}
type lanFrame struct {
	data   []byte
	backup bool
}
type playout struct {
	frames                             map[int]lanFrame
	next, latest, wait, extra, skipped int
}

// 以 20ms 为单位排序。首包预留 200ms，网络变差时为最后一份备份额外等最多 100ms。
func (q *playout) add(p lanPacket) {
	if q.frames == nil {
		q.frames = make(map[int]lanFrame)
		q.next = p.seq
		q.wait = 10 + q.extra
	}
	if p.seq < q.next {
		return
	}
	if p.seq-q.next > 20 {
		// 长时间阻塞后不追播过时的声音。
		q.skipped += p.seq - 10 - q.extra - q.next
		q.next = p.seq - 10 - q.extra
		for k := range q.frames {
			if k < q.next {
				delete(q.frames, k)
			}
		}
		q.wait = 0
	}
	q.latest = max(q.latest, p.seq)
	for _, lag := range []int{0, 3, 7, 12} {
		if len(p.data) < 2 {
			return
		}
		length := int(binary.BigEndian.Uint16(p.data))
		p.data = p.data[2:]
		if length > len(p.data) {
			return
		}
		i := p.seq - lag
		if i >= q.next && length > 0 && (lag == 0 || len(q.frames[i].data) == 0) {
			q.frames[i] = lanFrame{p.data[:length], lag != 0}
		}
		p.data = p.data[length:]
	}
}
func (q *playout) take() (lanFrame, bool) {
	if q.frames == nil {
		return lanFrame{}, false
	}
	if q.wait > 0 {
		q.wait--
		return lanFrame{}, false
	}
	if q.next > q.latest+5 {
		q.frames = nil
		return lanFrame{}, false
	}
	if len(q.frames[q.next].data) == 0 && q.latest < q.next+12 && q.extra < 5 {
		q.extra++
		return lanFrame{}, true
	}
	f := q.frames[q.next]
	delete(q.frames, q.next)
	q.next++
	return f, true
}
