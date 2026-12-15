// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"seam/internal/protocol"
)

func TestLostLinkReleasesInput(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	dev := newFakeDesktop()
	disconnected := make(chan PeerInfo, 1)
	n := NewNode(Options{LocalName: "mac", Device: dev, AudioEngine: &fakeAudio{},
		Observer: Observer{OnPeer: func(p PeerInfo) {
			if !p.Connected {
				disconnected <- p
			}
		}},
	})
	a, b := net.Pipe()
	defer b.Close()
	done := make(chan error, 1)
	go func() { done <- n.runPeerSession(ctx, a, true, DialCallbacks{}) }()
	// The other side still reads data, but stops acknowledging probes.
	go io.Copy(io.Discard, b)
	hello, err := encodeHello(helloPayload{Version: ProtocolVersion, Name: "win", Bounds: dev.bounds, PointerDeltas: true})
	if err != nil {
		t.Fatal(err)
	}
	send := func(code string, body []byte) {
		t.Helper()
		if err := protocol.NewWriter(b).Write(code, body); err != nil {
			t.Fatal(err)
		}
	}
	send(codeHello, hello)
	send(codePointer, encodeEventBody(protocol.Event{Kind: protocol.ButtonDown, ID: 1}))
	send(codeKeyboard, encodeEventBody(protocol.Event{Kind: protocol.KeyDown, ID: 9, Key: 0xef09}))
	send(codeFocus, []byte("win"))
	waitEvent(t, ctx, dev.injected, func(e protocol.Event) bool { return e.Kind == protocol.KeyDown })
	time.Sleep(2*heartbeatInterval + 100*time.Millisecond)
	if !n.Snapshot().Peers["win"].Stalled || !n.handleInput(protocol.Event{Kind: protocol.Check}).CapturePointer {
		t.Fatal("missing early warning before input recovery")
	}
	// Unrelated traffic must not hide a one-way connection failure.
	send(codePing, nil)
	if err := <-done; !errors.Is(err, ErrLinkTimeout) || !(<-disconnected).TimedOut {
		t.Fatalf("unexpected disconnect reason: %v", err)
	}
	waitEvent(t, ctx, dev.injected, func(e protocol.Event) bool { return e.Kind == protocol.KeyUp && e.ID == 9 })
	waitEvent(t, ctx, dev.injected, func(e protocol.Event) bool { return e.Kind == protocol.ButtonUp && e.ID == 1 })
	if d := n.handleInput(protocol.Event{Kind: protocol.ButtonDown, ID: 1}); d.CapturePointer || d.CaptureKeyboard || d.Consume || d.CaptureSwipes {
		t.Fatalf("local click still captured after timeout: %+v", d)
	}
	if s := n.Snapshot(); s.PointerFocus != "mac" || s.KeyboardFocus != "mac" || s.ActivePointer != "" {
		t.Fatal("local control not restored")
	}
}
