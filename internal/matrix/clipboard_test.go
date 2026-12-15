// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"math/rand/v2"
	"net"
	"sync"
	"testing"
	"time"

	"seam/internal/desktop"
	"seam/internal/protocol"
	"seam/internal/share"
)

func largeScreenshot(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 720, 512))
	rng := rand.New(rand.NewPCG(42, 17))
	for i := range img.Pix {
		img.Pix[i] = byte(rng.Uint32())
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	if out.Len() <= protocol.MaxFrame {
		t.Fatal("need more than one frame")
	}
	return out.Bytes()
}

func TestClipboardChunks(t *testing.T) {
	q := newPeerQueue()
	data := largeScreenshot(t)
	q.setClipboard(&clipboardTransfer{kind: clipPNG, data: data})
	var rx clipboardReceiver
	var stamp clipboardStamp
	for n := 0; n < len(data); n += clipChunk {
		if n != 0 {
			q.pushInput(codeKeyboard, nil)
		}
		select {
		case <-q.ready:
		default:
			t.Fatal("lost queue wakeup")
		}
		batch, _ := q.popBatch(32)
		if n != 0 && (len(batch) != 2 || batch[0].code != codeKeyboard) {
			t.Fatal("input delayed")
		}
		m := batch[len(batch)-1]
		if m.code != codeClipChunk || len(m.body)+4 > protocol.MaxFrame {
			t.Fatal("invalid packet")
		}
		c, ok := rx.push(m.body, stamp)
		if ok != (n+clipChunk >= len(data)) || (ok && !bytes.Equal(c.PNG, data)) {
			t.Fatal("invalid reassembly")
		}
	}
	if q.clip != nil || rx.data != nil {
		t.Fatal("retained completed transfer")
	}
	// A change of version, missing packets, or a new offset-zero item
	// must never result in a partially updated pasteboard.
	tx := &clipboardTransfer{kind: clipPNG, data: data}
	first, second := tx.next().body, tx.next().body
	rx.push(first, stamp)
	rx.push(second, clipboardStamp{local: 1})
	if rx.data != nil {
		t.Fatal("accepted stale image")
	}
	rx.push(first, stamp)
	rx.push(tx.next().body, stamp)
	if rx.data != nil {
		t.Fatal("accepted offset gap")
	}
	rx.push(first, stamp)
	text := &clipboardTransfer{kind: clipText, data: []byte("新内容")}
	if c, ok := rx.push(text.next().body, stamp); !ok || c.Text != "新内容" {
		t.Fatal("did not supersede stale image")
	}
	protocol.BE.PutUint32(first[1:], desktop.MaxClipboardPNG+1)
	for _, bad := range [][]byte{nil, first, second, make([]byte, clipHeader+clipChunk+1), {9, 0, 0, 0, 1, 0, 0, 0, 0, 1}, {1, 0, 0, 0, 1, 0, 0, 0, 0, 255}} {
		if _, ok := rx.push(bad, stamp); ok || rx.data != nil {
			t.Fatal("accepted malformed packet")
		}
	}
}

type clipDesktop struct {
	*fakeDesktop
	mu            sync.Mutex
	version       uint64
	value         desktop.ClipboardContent
	polls, writes int
}

func (d *clipDesktop) ClipboardVersion() uint64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.polls++
	return d.version
}

func (d *clipDesktop) ReadContent() (desktop.ClipboardContent, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.value, nil
}

func (d *clipDesktop) WriteContent(c desktop.ClipboardContent, v uint64) (uint64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if v != d.version {
		return 0, desktop.ErrClipboardChanged
	}
	d.version++
	d.writes++
	d.value = c
	return d.version, nil
}

func (d *clipDesktop) copy(c desktop.ClipboardContent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.version++
	d.value = c
}

func TestTwoWayClipboardSession(t *testing.T) {
	img := desktop.ClipboardContent{PNG: largeScreenshot(t)}
	text := desktop.ClipboardContent{Text: "多行 🖼\nSeam"}
	layout := share.Layout{Primary: "windows", Screens: map[string]share.Cell{"windows": {Column: 0}, "mac": {Column: 1}}}
	win := &clipDesktop{fakeDesktop: newFakeDesktop(), value: text}
	mac := &clipDesktop{fakeDesktop: newFakeDesktop(), value: img}
	node := func(name string, dev *clipDesktop) *Node {
		return NewNode(Options{LocalName: name, Layout: layout, Device: dev, Clipboard: true, AudioEngine: &fakeAudio{}})
	}
	left, right := node("windows", win), node("mac", mac)
	a, b := net.Pipe()
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	done := make(chan error, 2)
	go func() { done <- left.runPeerSession(ctx, a, true, DialCallbacks{}) }()
	go func() { done <- right.runPeerSession(ctx, b, false, DialCallbacks{}) }()
	wait := func(d *clipDesktop, check func() bool) {
		t.Helper()
		for {
			d.mu.Lock()
			ok := check()
			d.mu.Unlock()
			if ok {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal("clipboard timeout")
			case err := <-done:
				t.Fatalf("unexpected disconnect: %v", err)
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	wait(win, func() bool { return win.polls >= 3 })
	wait(mac, func() bool { return mac.polls >= 3 })
	// No history on connection. Copies sync even without pointer motion.
	mac.copy(img)
	wait(win, func() bool { return win.writes == 1 && bytes.Equal(win.value.PNG, img.PNG) })
	win.copy(img)
	wait(mac, func() bool { return mac.writes == 1 && bytes.Equal(mac.value.PNG, img.PNG) })
	win.copy(text)
	wait(mac, func() bool { return mac.writes == 2 && mac.value.Text == text.Text })
	mac.copy(text)
	wait(win, func() bool { return win.writes == 2 && win.value.Text == text.Text })
	left.mu.Lock()
	left.syncClipboardToLocked(left.peers["mac"])
	left.mu.Unlock()
	time.Sleep(3 * clipPoll)
	left.SetClipboard(false)
	mac.copy(img)
	time.Sleep(3 * clipPoll)
	win.mu.Lock()
	if win.writes != 2 || win.value.Text != text.Text {
		t.Error("echo or sharing while disabled")
	}
	prev := win.polls
	win.mu.Unlock()
	left.SetClipboard(true)
	wait(win, func() bool { return win.polls >= prev+4 })
	win.copy(img)
	wait(mac, func() bool { return mac.writes == 3 && bytes.Equal(mac.value.PNG, img.PNG) })
	cancel()
	<-done
	<-done
}
