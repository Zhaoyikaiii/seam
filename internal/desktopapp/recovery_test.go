// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"context"
	"crypto/tls"
	"sync/atomic"
	"testing"
	"time"

	"seam/internal/desktop"
	"seam/internal/matrix"
	"seam/internal/protocol"
	"seam/internal/transport"
)

type revocableDesktop struct {
	stubDesktop
	revoke chan struct{}
}

func (d *revocableDesktop) Capture(ctx context.Context, _ func(protocol.Event) desktop.Decision) error {
	select {
	case <-ctx.Done():
		return nil
	case <-d.revoke:
		return desktop.ErrAccessibility
	}
}

func TestAccessibilityRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	c := &Controller{dir: t.TempDir(), bgCancel: cancel, bgDone: make(chan struct{})}
	var err error
	c.config, err = loadConfig(c.dir)
	if err != nil {
		t.Fatal(err)
	}
	c.config.Listen = "127.0.0.1:0"
	cert, key, pin, err := identity(t.TempDir(), "remote-test")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := transport.PairingServerConfig(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", srv)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	device := stubDesktop{bounds: protocol.Rect{W: 1920, H: 1080}}
	peer := matrix.NewNode(matrix.Options{LocalName: "remote-test", Device: &device,
		Authorizer: func(context.Context, matrix.PairRequest, func()) bool { return true },
	})
	go peer.Serve(ctx, listener)
	c.cert, c.key, c.pin, err = identity(c.dir, c.config.localName())
	if err != nil {
		t.Fatal(err)
	}
	var allowed atomic.Bool
	revoke := make(chan struct{}, 1)
	go c.runBackground(ctx, func(bool) (desktop.Desktop, error) {
		if !allowed.Load() {
			return nil, desktop.ErrAccessibility
		}
		return &revocableDesktop{stubDesktop: device, revoke: revoke}, nil
	}, 10*time.Millisecond)
	defer Shutdown(c)
	wait := func(phase string) Status {
		t.Helper()
		for {
			s := c.Status()
			if s.Phase == phase {
				return s
			}
			if ctx.Err() != nil {
				t.Fatalf("wanted %s, got %s (%s)", phase, s.Phase, s.Error)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	for i := 0; i < 2; i++ {
		if s := wait("permission"); s.Error == "" || s.ListenPort != 0 || len(s.Peers) != 0 {
			t.Fatalf("unexpected permission state: %+v", s)
		}
		allowed.Store(true)
		if s := wait("listening"); s.Error != "" || s.ListenPort == 0 {
			t.Fatalf("service did not recover: %+v", s)
		}
		if err := c.ConnectPeer(listener.Addr().String(), pin, "remote-test"); err != nil {
			t.Fatal(err)
		}
		wait("connected")
		allowed.Store(false)
		revoke <- struct{}{}
		s := wait("permission")
		if s.Focus != s.LocalName || s.KeyboardFocus != s.LocalName || s.ActivePointer != "" {
			t.Fatalf("permission revocation left remote focus: %+v", s)
		}
		for len(peer.Snapshot().Peers) > 0 {
			if ctx.Err() != nil {
				t.Fatal("peer still connected after permission revoked")
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func TestRetryLinkStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	cert, key, pin, err := identity(t.TempDir(), "win")
	if err != nil {
		t.Fatal(err)
	}
	srvTLS, err := transport.PairingServerConfig(cert, key)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", srvTLS)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	device := &stubDesktop{bounds: protocol.Rect{W: 1920, H: 1080}}
	server := matrix.NewNode(matrix.Options{LocalName: "win", Device: device,
		Authorizer: func(context.Context, matrix.PairRequest, func()) bool { return true },
	})
	go server.Serve(ctx, listener)

	c := &Controller{dir: t.TempDir()}
	c.cert, c.key, c.pin, err = identity(c.dir, "mac")
	if err != nil {
		t.Fatal(err)
	}
	c.config.trustPeer(pin, "win")
	c.node = matrix.NewNode(matrix.Options{LocalName: "mac", Device: device, Observer: matrix.Observer{OnPeer: c.onPeer}})
	addr := listener.Addr().String()
	wait := func(state string) {
		t.Helper()
		for {
			s := c.Status()
			if r := s.Recovery; r != nil && r.Name == "win" && r.State == state {
				if state == "retrying" && (r.Attempt != 1 || r.Limit != 3 || s.Focus != "mac") {
					t.Fatalf("missing local control or retry count: %+v", s)
				}
				return
			}
			if ctx.Err() != nil {
				t.Fatalf("missing %s, got %+v", state, s.Recovery)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	for _, stop := range []bool{true, false} {
		dial, stopDial := context.WithCancel(ctx)
		c.outgoingCtx, c.outgoingCancel = dial, stopDial
		c.onPeer(matrix.PeerInfo{Name: "win", TimedOut: true})
		wait("lost")
		done := make(chan error, 1)
		go func() { done <- c.retryLink(dial, c.node, "win", addr, pin) }()
		wait("retrying")
		if stop {
			c.DismissRecovery("win")
		} else {
			wait("restored")
			if _, connected := c.Status().Peers["win"]; !connected {
				t.Fatal("showed recovery before reconnecting")
			}
			c.DisconnectPeer("win")
		}
		if err := <-done; err != nil && !stop {
			t.Fatal(err)
		}
		stopDial()
		if s := c.Status(); s.Recovery != nil || len(s.Peers) != 0 {
			t.Fatalf("manual disconnect rearmed recovery: %+v", s)
		}
	}
}
