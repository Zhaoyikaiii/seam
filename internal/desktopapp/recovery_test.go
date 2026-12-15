// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"context"
	"crypto/tls"
	"testing"
	"time"

	"seam/internal/matrix"
	"seam/internal/protocol"
	"seam/internal/transport"
)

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
