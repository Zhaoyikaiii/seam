// SPDX-License-Identifier: GPL-2.0-only

package share

import (
	"context"
	"crypto/tls"
	"io"
	"log"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"deskflow-go/internal/desktop"
	"deskflow-go/internal/protocol"
	"deskflow-go/internal/transport"
)

type testDevice struct {
	events   chan protocol.Event
	position chan desktop.Decision
	input    chan protocol.Event
	mu       sync.Mutex
	text     string
}

func newTestDevice(text string) *testDevice {
	return &testDevice{
		events: make(chan protocol.Event, 16), position: make(chan desktop.Decision, 16), input: make(chan protocol.Event, 16), text: text,
	}
}
func (d *testDevice) Bounds() protocol.Rect { return protocol.Rect{W: 800, H: 600} }
func (d *testDevice) Capture(ctx context.Context, f func(protocol.Event) desktop.Decision) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case e := <-d.events:
			d.position <- f(e)
		}
	}
}
func (d *testDevice) Wake()                         { d.events <- protocol.Event{Kind: protocol.Check} }
func (d *testDevice) Close()                        {}
func (d *testDevice) Inject(e protocol.Event) error { d.input <- e; return nil }
func (d *testDevice) ReadClipboard() (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.text, nil
}
func (d *testDevice) WriteClipboard(text string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.text = text
	return nil
}

func TestSessionTLSInputAndClipboard(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	host, remote := newTestDevice("主机 clipboard"), newTestDevice("old")
	serverCRT, serverKey, serverPins := identity(t, "server")
	clientCRT, clientKey, clientPins := identity(t, "client")
	serverTLS, err := transport.ServerConfig(serverCRT, serverKey, clientPins, false)
	if err != nil {
		t.Fatal(err)
	}
	clientTLS, err := transport.ClientConfig(clientCRT, clientKey, serverPins)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	logger := log.New(io.Discard, "", 0)
	layout := Layout{Primary: "host", Screens: map[string]Cell{"host": {0, 0}, "peer": {1, 0}}}
	serverDone := make(chan error, 1)
	go func() {
		serverDone <- Serve(ctx, tls.NewListener(listener, serverTLS), host, layout, protocol.MagicBarrier, true, logger)
	}()
	wrong, err := transport.ClientConfig(clientCRT, clientKey, clientPins)
	if err != nil {
		t.Fatal(err)
	}
	if err := Connect(ctx, listener.Addr().String(), "peer", wrong, remote, true, false, logger); err == nil {
		t.Fatal("accepted a server with an untrusted certificate")
	}
	clientCtx, disconnect := context.WithCancel(ctx)
	defer disconnect()
	clientDone := make(chan error, 1)
	go func() {
		clientDone <- Connect(clientCtx, listener.Addr().String(), "peer", clientTLS, remote, true, false, logger)
	}()
	deadline := time.After(3 * time.Second)
	for {
		host.events <- protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 799, Y: 265}}
		select {
		case <-deadline:
			t.Fatal("client never became active")
		case position := <-host.position:
			if position.Capture {
				goto entered
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
entered:
	if e := take(t, ctx, remote.input); e.Kind != protocol.Move || e.X != 1 || e.Y != 265 {
		t.Fatal(e)
	}
	waitClipboard(t, ctx, remote, "主机 clipboard")
	host.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'q', ID: 24}
	if e := take(t, ctx, remote.input); e.Kind != protocol.KeyDown || e.Key != 'q' {
		t.Fatal(e)
	}
	host.events <- protocol.Event{Kind: protocol.KeyUp, Key: 'q', ID: 24}
	if e := take(t, ctx, remote.input); e.Kind != protocol.KeyUp {
		t.Fatal(e)
	}
	_ = remote.WriteClipboard("客户端 clipboard")
	host.events <- protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: -3}}
	waitClipboard(t, ctx, host, "客户端 clipboard")
	host.events <- protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 799, Y: 275}}
	if e := take(t, ctx, remote.input); e.Kind != protocol.Move {
		t.Fatal(e)
	}
	host.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'a', ID: 25}
	if e := take(t, ctx, remote.input); e.Kind != protocol.KeyDown {
		t.Fatal(e)
	}
	disconnect()
	if e := take(t, ctx, remote.input); e.Kind != protocol.KeyUp || e.Key != 'a' {
		t.Fatal(e)
	}
	select {
	case err := <-clientDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not shut down")
	}
}

func identity(t *testing.T, name string) (string, string, transport.Pins) {
	t.Helper()
	dir := t.TempDir()
	cert, key := filepath.Join(dir, name+".pem"), filepath.Join(dir, name+".key")
	if err := transport.Generate(cert, key, name); err != nil {
		t.Fatal(err)
	}
	sum, err := transport.Fingerprint(cert)
	if err != nil {
		t.Fatal(err)
	}
	pins, err := transport.ParsePins(sum)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key, pins
}

func take(t *testing.T, ctx context.Context, input <-chan protocol.Event) protocol.Event {
	t.Helper()
	select {
	case e := <-input:
		return e
	case <-ctx.Done():
		t.Fatal(ctx.Err())
		return protocol.Event{}
	}
}

func waitClipboard(t *testing.T, ctx context.Context, d *testDevice, want string) {
	t.Helper()
	for {
		if value, _ := d.ReadClipboard(); value == want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("clipboard never reached %q", want)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestOutboxKeepsMotionAndKeyOrder(t *testing.T) {
	q := newOutbox()
	for _, e := range []protocol.Event{
		{Kind: protocol.Move, Point: protocol.Point{X: 1}},
		{Kind: protocol.Move, Point: protocol.Point{X: 2}},
		{Kind: protocol.KeyDown},
		{Kind: protocol.Move, Point: protocol.Point{X: 3}},
		{Kind: protocol.Move, Point: protocol.Point{X: 4}},
		{Kind: protocol.KeyUp},
	} {
		if !q.push(e) {
			t.Fatal("queue closed")
		}
	}
	var output [8]protocol.Event
	n, _, _, _ := q.pop(output[:])
	if n != 4 || output[0].X != 2 || output[1].Kind != protocol.KeyDown || output[2].X != 4 || output[3].Kind != protocol.KeyUp {
		t.Fatalf("unexpected queue: %+v", output[:n])
	}
}

func TestPanelShortcutRestoresPrimaryWithoutForwardingSpace(t *testing.T) {
	layout := Layout{Primary: "host", Screens: map[string]Cell{"host": {}, "peer": {Column: 1}}}
	bounds := protocol.Rect{W: 800, H: 600}
	routes := newRouter(layout, bounds, false)
	remote := &peer{name: "peer", rect: bounds, queue: newOutbox()}
	routes.add(remote)
	opened := 0
	routes.onPanel = func() { opened++ }
	if result := routes.handle(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 799, Y: 300}}); !result.Capture {
		t.Fatal("failed to enter remote screen")
	}
	result := routes.handle(protocol.Event{Kind: protocol.KeyDown, Key: ' ', Mods: protocol.Control | protocol.Alt})
	if opened != 1 || result.Capture || !result.Warp || routes.active != nil {
		t.Fatalf("shortcut failed to restore primary: %+v, calls=%d", result, opened)
	}
	var output [8]protocol.Event
	n, _, _, _ := remote.queue.pop(output[:])
	if n != 2 || output[0].Kind != protocol.Enter || output[1].Kind != protocol.Leave {
		t.Fatalf("launcher shortcut leaked to remote: %+v", output[:n])
	}
}

func BenchmarkOutboxMotion(b *testing.B) {
	q := newOutbox()
	var result [32]protocol.Event
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q.push(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: i}})
		if i%16 == 15 {
			q.pop(result[:])
			<-q.ready
		}
	}
}
