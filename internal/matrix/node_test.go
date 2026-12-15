// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"io"
	"log"
	"net"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"seam/internal/audio"
	"seam/internal/desktop"
	"seam/internal/protocol"
	"seam/internal/share"
	"seam/internal/transport"
)

type fakeDesktop struct {
	events    chan protocol.Event
	decisions chan desktop.Decision
	injected  chan protocol.Event
	bounds    protocol.Rect
}

func newFakeDesktop() *fakeDesktop {
	return &fakeDesktop{
		events:    make(chan protocol.Event, 32),
		decisions: make(chan desktop.Decision, 32),
		injected:  make(chan protocol.Event, 32),
		bounds:    protocol.Rect{W: 1920, H: 1080},
	}
}

func (d *fakeDesktop) Bounds() protocol.Rect { return d.bounds }
func (d *fakeDesktop) PointerPosition() (protocol.Point, bool) {
	return protocol.Point{X: 326, Y: 245}, true
}
func (d *fakeDesktop) Close()                {}
func (d *fakeDesktop) Wake() {
	select {
	case d.events <- protocol.Event{Kind: protocol.Check}:
	default:
	}
}
func (d *fakeDesktop) Capture(ctx context.Context, handle func(protocol.Event) desktop.Decision) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case e := <-d.events:
			dec := handle(e)
			select {
			case d.decisions <- dec:
			default:
			}
		}
	}
}
func (d *fakeDesktop) Inject(e protocol.Event) error {
	d.injected <- e
	return nil
}
func (d *fakeDesktop) ReadClipboard() (string, error) { return "", desktop.ErrNoText }
func (d *fakeDesktop) WriteClipboard(string) error    { return nil }

type fakeAudio struct {
	mu       sync.Mutex
	rendered [][]byte
	mutes    chan bool
}

func (a *fakeAudio) Capture(ctx context.Context, mute bool, onFrame func([]byte)) error {
	if a.mutes != nil {
		a.mutes <- mute
	}
	frame := make([]byte, audio.FrameBytes)
	binary.LittleEndian.PutUint16(frame[0:], uint16(8888))
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			onFrame(frame)
		}
	}
}

func (a *fakeAudio) Render(ctx context.Context, mixer *audio.Mixer) error {
	buf := make([]byte, audio.FrameBytes)
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if mixer.Pop(buf) {
				cp := make([]byte, len(buf))
				copy(cp, buf)
				a.mu.Lock()
				a.rendered = append(a.rendered, cp)
				a.mu.Unlock()
			}
		}
	}
}

func (a *fakeAudio) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.rendered)
}

func makeCert(t *testing.T, name string) (string, string, transport.Pins) {
	t.Helper()
	dir := t.TempDir()
	crt, key := filepath.Join(dir, name+".pem"), filepath.Join(dir, name+".key")
	if err := transport.Generate(crt, key, name); err != nil {
		t.Fatal(err)
	}
	fp, err := transport.Fingerprint(crt)
	if err != nil {
		t.Fatal(err)
	}
	pins, err := transport.ParsePins(fp)
	if err != nil {
		t.Fatal(err)
	}
	return crt, key, pins
}

// TestBidirectionalSplitRoutingAndAudio proves the exact user scenario:
// Mac trackpad controls Windows pointer, Windows keyboard types into Mac,
// and Mac audio streams into Windows speakers — simultaneously over one mTLS link!
func TestBidirectionalSplitRoutingAndAudio(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	winCRT, winKey, winPins := makeCert(t, "windows")
	macCRT, macKey, macPins := makeCert(t, "macbook")
	srvTLS, err := transport.ServerConfig(winCRT, winKey, macPins, false)
	if err != nil {
		t.Fatal(err)
	}
	cliTLS, err := transport.ClientConfig(macCRT, macKey, winPins)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	layout := share.Layout{
		Primary: "windows",
		Screens: map[string]share.Cell{"windows": {Column: 0}, "macbook": {Column: 1}},
	}
	winDev, macDev := newFakeDesktop(), newFakeDesktop()
	winAudio, macAudio := &fakeAudio{}, &fakeAudio{mutes: make(chan bool, 4)}
	logger := log.New(io.Discard, "", 0)

	// Configure the exact hybrid workflow:
	// Pointer: macbook -> windows
	// Keyboard: windows -> macbook
	// Audio: macbook -> windows
	hybrid := RoutingState{
		Pointer:  PointerRoute{Source: "macbook", Target: "windows"},
		Keyboard: KeyboardRoute{Source: "windows", Target: "macbook"},
		Audio:    AudioRoute{Enabled: true, Sources: []string{"macbook"}, Target: "windows", MuteSource: true},
		PresetID: "hybrid",
		Revision: 2,
	}

	winNode := NewNode(Options{
		LocalName:   "windows",
		Layout:      layout,
		Routing:     hybrid,
		Presets:     DefaultPresets("windows", "macbook"),
		Device:      winDev,
		AudioEngine: winAudio,
		Logger:      logger,
	})
	macNode := NewNode(Options{
		LocalName:   "macbook",
		Layout:      layout,
		Routing:     DefaultRouting("macbook", "windows"),
		Presets:     DefaultPresets("macbook", "windows"),
		Device:      macDev,
		AudioEngine: macAudio,
		Logger:      logger,
	})

	srvDone := make(chan error, 1)
	go func() { srvDone <- winNode.Serve(ctx, tls.NewListener(listener, srvTLS)) }()

	cliCtx, cliCancel := context.WithCancel(ctx)
	cliDone := make(chan error, 1)
	go func() { cliDone <- macNode.Connect(cliCtx, listener.Addr().String(), cliTLS, false) }()

	// Wait until both peers are connected and synced to Revision 2.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("peers failed to sync: win=%+v mac=%+v", winNode.Snapshot(), macNode.Snapshot())
		}
		if winNode.Snapshot().Peers["macbook"].Connected && macNode.Snapshot().Routing.Revision == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 1. Verify Mac captures POINTER only (not keyboard), and forwards pointer delta to Windows!
	macDev.events <- protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: 15, Y: -8}}
	gotWinPtr := waitEvent(t, ctx, winDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.Relative && e.X == 15 && e.Y == -8
	})
	if gotWinPtr.X != 15 || gotWinPtr.Y != -8 {
		t.Fatalf("unexpected pointer event on windows: %+v", gotWinPtr)
	}

	// 2. Simultaneously verify Windows captures KEYBOARD only (not pointer), and forwards typing to Mac!
	winDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'h', ID: 35}
	gotMacKey := waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.KeyDown && e.Key == 'h'
	})
	if gotMacKey.Key != 'h' {
		t.Fatalf("unexpected keyboard event on macbook: %+v", gotMacKey)
	}

	// 3. Verify Mac system audio streams over LAN and renders on Windows speakers!
	audioDeadline := time.Now().Add(2 * time.Second)
	for winAudio.count() == 0 {
		if time.Now().After(audioDeadline) {
			t.Fatal("expected audio frames rendered on windows")
		}
		time.Sleep(15 * time.Millisecond)
	}

	// 切换源端静音时必须重建采集，且保留同一个网络连接。
	for i, want := range []bool{true, false, true} {
		if i > 0 {
			next := winNode.Snapshot().Routing
			next.Audio.MuteSource = want
			winNode.SetRouting(next)
		}
		select {
		case got := <-macAudio.mutes:
			if got != want {
				t.Fatalf("capture mute=%v, want %v", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("capture did not start with mute=%v", want)
		}
	}

	// 4. Test live Leader sequence (DefaultLeader -> a -> t) toggles audio and syncs to peer!
	leaderMods := uint16(protocol.Control | protocol.Alt)
	if runtime.GOOS == "darwin" {
		leaderMods = uint16(protocol.Super | protocol.Alt)
	}
	winDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'l', Mods: leaderMods}
	winDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'a'}
	winDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 't'}
	syncDeadline := time.Now().Add(2 * time.Second)
	for {
		if time.Now().After(syncDeadline) {
			t.Fatalf("hotkey route update never synced: win=%+v mac=%+v", winNode.Snapshot().Routing, macNode.Snapshot().Routing)
		}
		if macNode.Snapshot().Routing.Revision > 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	cliCancel()
	<-cliDone
	cancel()
	<-srvDone
}

func TestLeaderKeyMultiStepSequenceAndCustomAction(t *testing.T) {
	layout := share.Layout{
		Primary: "windows",
		Screens: map[string]share.Cell{"windows": {Column: 0}, "macbook": {Column: 1}},
	}
	dev := newFakeDesktop()
	km := Keymap{
		Leader:    "Alt+Space",
		TimeoutMs: 1500,
		Bindings: []KeyBinding{
			{ID: "b1", Label: "键盘切到 Mac", Mode: BindModeLeader, Sequence: "k m", Action: ActionSetKeyboard, Source: "windows", Target: "macbook"},
			{ID: "b2", Label: "键盘切回 Win", Mode: BindModeLeader, Sequence: "k w", Action: ActionSetKeyboard, Source: "windows", Target: "windows"},
			{ID: "b3", Label: "开关音频", Mode: BindModeLeader, Sequence: "a", Action: ActionToggleAudio},
		},
	}
	node := NewNode(Options{
		LocalName: "windows",
		Layout:    layout,
		Routing:   DefaultRouting("windows", "macbook"),
		Presets:   DefaultPresets("windows", "macbook"),
		Keymap:    km,
		Device:    dev,
	})
	// Attach a mock online peer so keyboard routing to macbook activates cleanly.
	node.peers["macbook"] = &remotePeer{info: PeerInfo{Name: "macbook", Connected: true}, rect: dev.bounds, queue: newPeerQueue()}

	// Step 1: Press Leader key (Alt+Space) -> enters LeaderPending mode and consumes key!
	d1 := node.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: ' ', Mods: protocol.Alt, Local: true})
	if !d1.Consume || !d1.LeaderPending {
		t.Fatalf("expected LeaderPending after Alt+Space, got %+v", d1)
	}
	if !node.Snapshot().Leader.Active || len(node.Snapshot().Leader.Hints) == 0 {
		t.Fatalf("expected active leader snapshot with hints, got %+v", node.Snapshot().Leader)
	}

	// Step 2: Press 'k' (prefix of "k m" and "k w") -> stays LeaderPending!
	d2 := node.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: 'k', Local: true})
	if !d2.Consume || !d2.LeaderPending {
		t.Fatalf("expected LeaderPending after prefix 'k', got %+v", d2)
	}
	if node.Snapshot().Leader.Prefix != "k" {
		t.Fatalf("expected prefix 'k', got %q", node.Snapshot().Leader.Prefix)
	}

	// Step 3: Press 'm' -> executes "k m" (Keyboard -> macbook), exits LeaderPending, captures Keyboard!
	d3 := node.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: 'm', Local: true})
	if !d3.Consume || d3.LeaderPending || !d3.CaptureKeyboard {
		t.Fatalf("expected keyboard capture after 'k m', got %+v", d3)
	}
	if got := node.Snapshot().Routing.Keyboard.Target; got != "macbook" {
		t.Fatalf("expected keyboard target macbook, got %q", got)
	}

	// Step 4: Single-key Leader sequence: Alt+Space -> 'a' toggles audio state!
	wasEnabled := node.Snapshot().Routing.Audio.Enabled
	node.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: ' ', Mods: protocol.Alt})
	d4 := node.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: 'a'})
	if !d4.Consume || d4.LeaderPending {
		t.Fatalf("expected clean exit after 'a', got %+v", d4)
	}
	if node.Snapshot().Routing.Audio.Enabled == wasEnabled {
		t.Fatal("expected audio state to toggle after Leader -> a")
	}
}

// TestEdgeCrossingKeyboardFollowsAcrossPeers proves:
// Mac trackpad moves across screen edges (macbook <-> windows),
// and Windows keyboard automatically follows whichever screen the cursor enters!
func TestEdgeCrossingKeyboardFollowsAcrossPeers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	winCRT, winKey, winPins := makeCert(t, "windows")
	macCRT, macKey, macPins := makeCert(t, "macbook")
	srvTLS, err := transport.ServerConfig(winCRT, winKey, macPins, false)
	if err != nil {
		t.Fatal(err)
	}
	cliTLS, err := transport.ClientConfig(macCRT, macKey, winPins)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	// Layout: windows is at column 0, macbook is to the right at column 1.
	layout := share.Layout{
		Primary: "windows",
		Screens: map[string]share.Cell{"windows": {Column: 0}, "macbook": {Column: 1}},
	}
	winDev, macDev := newFakeDesktop(), newFakeDesktop()
	logger := log.New(io.Discard, "", 0)

	// Mac trackpad (edge-crossing) + Windows keyboard (follows pointer) + Audio -> windows
	route := RoutingState{
		Pointer:  PointerRoute{Source: "macbook", Target: RouteEdge},
		Keyboard: KeyboardRoute{Source: "windows", Target: RouteFollow},
		Audio:    AudioRoute{Enabled: true, Sources: []string{}, Target: "windows", MuteSource: true},
		PresetID: "hybrid",
		Revision: 2,
	}

	winNode := NewNode(Options{
		LocalName: "windows", Layout: layout, Routing: route,
		Presets: DefaultPresets("windows", "macbook"), Device: winDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})
	macNode := NewNode(Options{
		LocalName: "macbook", Layout: layout, Routing: DefaultRouting("macbook", "windows"),
		Presets: DefaultPresets("macbook", "windows"), Device: macDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})

	srvDone := make(chan error, 1)
	go func() { srvDone <- winNode.Serve(ctx, tls.NewListener(listener, srvTLS)) }()
	cliCtx, cliCancel := context.WithCancel(ctx)
	cliDone := make(chan error, 1)
	go func() { cliDone <- macNode.Connect(cliCtx, listener.Addr().String(), cliTLS, false) }()

	// Wait until Mac announces initial pointerFocus="macbook" to Windows -> Windows keyboard follows to macbook!
	deadline := time.Now().Add(3 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("expected windows keyboard focus to follow macbook: win=%+v mac=%+v", winNode.Snapshot(), macNode.Snapshot())
		}
		if winNode.Snapshot().KeyboardFocus == "macbook" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Step 1: Cursor is on macbook -> typing on Windows keyboard sends 'a' to macbook!
	winDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'a', ID: 30}
	waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.KeyDown && e.Key == 'a'
	})

	// Step 2: Mac trackpad glides to left edge (x=0) -> crosses onto windows!
	macDev.events <- protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 0, Y: 500}}
	deadline = time.Now().Add(3 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("expected windows keyboard focus to return to windows: win=%+v mac=%+v", winNode.Snapshot(), macNode.Snapshot())
		}
		if winNode.Snapshot().KeyboardFocus == "windows" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Step 3: Mac trackpad moves right past windows right edge -> returns to macbook -> Windows keyboard follows back to macbook!
	macDev.events <- protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: 50, Y: 0}}
	deadline = time.Now().Add(3 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("expected windows keyboard focus to follow back to macbook: win=%+v mac=%+v", winNode.Snapshot(), macNode.Snapshot())
		}
		if winNode.Snapshot().KeyboardFocus == "macbook" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	cliCancel()
	<-cliDone
	cancel()
	<-srvDone
}

// TestAnyKeyboardFollowsPointerAcrossBothMachines proves that with
// Pointer(any -> edge) and Keyboard(any -> follow), BOTH Windows keyboard
// and Mac keyboard automatically type into whichever computer the cursor is on!
func TestAnyKeyboardFollowsPointerAcrossBothMachines(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	winCRT, winKey, winPins := makeCert(t, "windows")
	macCRT, macKey, macPins := makeCert(t, "macbook")
	srvTLS, err := transport.ServerConfig(winCRT, winKey, macPins, false)
	if err != nil {
		t.Fatal(err)
	}
	cliTLS, err := transport.ClientConfig(macCRT, macKey, winPins)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	layout := share.Layout{
		Primary: "windows",
		Screens: map[string]share.Cell{"windows": {Column: 0}, "macbook": {Column: 1}},
	}
	winDev, macDev := newFakeDesktop(), newFakeDesktop()
	logger := log.New(io.Discard, "", 0)

	anyRoute := RoutingState{
		Pointer:  PointerRoute{Source: RouteAny, Target: RouteEdge},
		Keyboard: KeyboardRoute{Source: RouteAny, Target: RouteFollow},
		Audio:    AudioRoute{Enabled: true, Target: "windows", MuteSource: true},
		Revision: 2,
	}

	winNode := NewNode(Options{
		LocalName: "windows", Layout: layout, Routing: anyRoute,
		Presets: DefaultPresets("windows", "macbook"), Device: winDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})
	macNode := NewNode(Options{
		LocalName: "macbook", Layout: layout, Routing: DefaultRouting("macbook", "windows"),
		Presets: DefaultPresets("macbook", "windows"), Device: macDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})

	srvDone := make(chan error, 1)
	go func() { srvDone <- winNode.Serve(ctx, tls.NewListener(listener, srvTLS)) }()
	cliCtx, cliCancel := context.WithCancel(ctx)
	cliDone := make(chan error, 1)
	go func() { cliDone <- macNode.Connect(cliCtx, listener.Addr().String(), cliTLS, false) }()

	deadline := time.Now().Add(3 * time.Second)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("peers failed to connect: win=%+v mac=%+v", winNode.Snapshot(), macNode.Snapshot())
		}
		if winNode.Snapshot().Peers["macbook"].Connected && macNode.Snapshot().Routing.Revision == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 1. Windows mouse crosses right edge -> enters macbook!
	// Now cursor is on macbook -> Windows keyboard types 'w' and it arrives on macbook!
	winDev.events <- protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 1919, Y: 500}}
	deadline = time.Now().Add(3 * time.Second)
	for macNode.Snapshot().KeyboardFocus != "macbook" || winNode.Snapshot().KeyboardFocus != "macbook" {
		if time.Now().After(deadline) {
			t.Fatalf("focus did not sync to macbook: win=%+v mac=%+v", winNode.Snapshot(), macNode.Snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}
	winDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'w', ID: 17}
	waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.KeyDown && e.Key == 'w'
	})
	// Losing keyboard focus while Win is held must release Command on
	// the Mac, even when the physical key-up happens back on Windows.
	winDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 0xefeb, ID: 0x5b, Mods: protocol.Super}
	waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.KeyDown && e.Key == 0xefeb
	})

	// 2. Mac trackpad crosses left edge -> moves cursor onto windows!
	// Now cursor is on windows -> Mac keyboard types 'm' and it arrives on windows!
	macDev.events <- protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 0, Y: 500}}
	released := waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.KeyUp && e.Key == 0xefeb
	})
	if released.Mods != 0 {
		t.Fatalf("Win remained held on focus loss: %+v", released)
	}
	deadline = time.Now().Add(3 * time.Second)
	for macNode.Snapshot().KeyboardFocus != "windows" || winNode.Snapshot().KeyboardFocus != "windows" {
		if time.Now().After(deadline) {
			t.Fatalf("focus did not sync to windows: win=%+v mac=%+v", winNode.Snapshot(), macNode.Snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}
	macDev.events <- protocol.Event{Kind: protocol.KeyDown, Key: 'm', ID: 46}
	waitEvent(t, ctx, winDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.KeyDown && e.Key == 'm'
	})

	cliCancel()
	<-cliDone
	cancel()
	<-srvDone
}

// TestOneClickPairApprovalHandshake proves zero-config mTLS 1-click invite/accept:
// macbook dials windows -> windows receives PairRequest -> macbook receives OnWait ->
// windows approves -> both immediately enter live encrypted session!
func TestOneClickPairApprovalHandshake(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	winCRT, winKey, _ := makeCert(t, "windows")
	macCRT, macKey, _ := makeCert(t, "macbook")
	srvTLS, err := transport.PairingServerConfig(winCRT, winKey)
	if err != nil {
		t.Fatal(err)
	}
	winFP, err := transport.Fingerprint(winCRT)
	if err != nil {
		t.Fatal(err)
	}
	cliTLS, err := transport.PairingClientConfig(macCRT, macKey, winFP)
	if err != nil {
		t.Fatal(err)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	layout := share.Layout{
		Primary: "windows",
		Screens: map[string]share.Cell{"windows": {Column: 0}, "macbook": {Column: 1}},
	}
	winDev, macDev := newFakeDesktop(), newFakeDesktop()
	logger := log.New(io.Discard, "", 0)

	approveCh := make(chan bool, 1)
	reqSeen := make(chan PairRequest, 1)

	winNode := NewNode(Options{
		LocalName: "windows", Layout: layout, Routing: DefaultRouting("windows", "macbook"),
		Presets: DefaultPresets("windows", "macbook"), Device: winDev, AudioEngine: &fakeAudio{}, Logger: logger,
		Authorizer: func(ctx context.Context, req PairRequest, onWait func()) bool {
			onWait()
			reqSeen <- req
			select {
			case ok := <-approveCh:
				return ok
			case <-ctx.Done():
				return false
			}
		},
	})
	macNode := NewNode(Options{
		LocalName: "macbook", Layout: layout, Routing: DefaultRouting("macbook", "windows"),
		Presets: DefaultPresets("macbook", "windows"), Device: macDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})

	srvDone := make(chan error, 1)
	go func() { srvDone <- winNode.Serve(ctx, tls.NewListener(listener, srvTLS)) }()

	waited := make(chan string, 1)
	accepted := make(chan string, 1)
	dialCtx, dialCancel := context.WithCancel(ctx)
	dialDone := make(chan error, 1)
	go func() {
		dialDone <- macNode.DialPeer(dialCtx, listener.Addr().String(), cliTLS, DialCallbacks{
			ExpectApproval: true,
			OnWait:         func(name, _, _ string) { waited <- name },
			OnAccepted:     func(name, _, _ string) { accepted <- name },
		})
	}()

	select {
	case req := <-reqSeen:
		if req.Name != "macbook" || req.Fingerprint == "" {
			t.Fatalf("unexpected pair request: %+v", req)
		}
	case <-ctx.Done():
		t.Fatal("windows never received incoming pair request")
	}
	select {
	case name := <-waited:
		if name != "windows" {
			t.Fatalf("expected wait on windows, got %q", name)
		}
	case <-ctx.Done():
		t.Fatal("macbook never received MREQ wait notification")
	}

	// Simulate user clicking "Accept" on Windows!
	approveCh <- true

	select {
	case name := <-accepted:
		if name != "windows" {
			t.Fatalf("expected accepted by windows, got %q", name)
		}
	case <-ctx.Done():
		t.Fatal("macbook never received MACC acceptance")
	}

	deadline := time.Now().Add(2 * time.Second)
	for !winNode.Snapshot().Peers["macbook"].Connected || !macNode.Snapshot().Peers["windows"].Connected {
		if time.Now().After(deadline) {
			t.Fatal("peers did not enter live session after accept")
		}
		time.Sleep(10 * time.Millisecond)
	}

	dialCancel()
	<-dialDone
	cancel()
	<-srvDone
}

func TestLiveLayoutPresetSwitchSyncsToPeer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	winCRT, winKey, winPins := makeCert(t, "windows")
	macCRT, macKey, macPins := makeCert(t, "macbook")
	srvTLS, err := transport.ServerConfig(winCRT, winKey, macPins, false)
	if err != nil {
		t.Fatal(err)
	}
	cliTLS, err := transport.ClientConfig(macCRT, macKey, winPins)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	lPresets := DefaultLayoutPresets("windows", "macbook")
	winDev, macDev := newFakeDesktop(), newFakeDesktop()
	logger := log.New(io.Discard, "", 0)

	winNode := NewNode(Options{
		LocalName: "windows", Layout: lPresets[0].Layout, LayoutPresets: lPresets, ActiveLayoutID: lPresets[0].ID,
		Routing: DefaultRouting("windows", "macbook"), Device: winDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})
	macNode := NewNode(Options{
		LocalName: "macbook", Layout: lPresets[0].Layout, LayoutPresets: lPresets, ActiveLayoutID: lPresets[0].ID,
		Routing: DefaultRouting("macbook", "windows"), Device: macDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})

	srvDone := make(chan error, 1)
	go func() { srvDone <- winNode.Serve(ctx, tls.NewListener(listener, srvTLS)) }()
	cliCtx, cliCancel := context.WithCancel(ctx)
	cliDone := make(chan error, 1)
	go func() { cliDone <- macNode.Connect(cliCtx, listener.Addr().String(), cliTLS, false) }()

	deadline := time.Now().Add(3 * time.Second)
	for !winNode.Snapshot().Peers["macbook"].Connected {
		if time.Now().After(deadline) {
			t.Fatal("peer failed to connect")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Switch to "macbook on left" (column -1) live!
	applied, ok := winNode.ApplyLayoutPreset("layout-left")
	if !ok || applied.Screens["macbook"].Column != -1 {
		t.Fatalf("failed to apply layout-left: %+v", applied)
	}

	// Verify macbook receives the updated relative layout via MLAY!
	deadline = time.Now().Add(2 * time.Second)
	for macNode.Snapshot().Layout.Screens["macbook"].Column != -1 {
		if time.Now().After(deadline) {
			t.Fatalf("macbook layout never synced: %+v", macNode.Snapshot().Layout)
		}
		time.Sleep(10 * time.Millisecond)
	}

	cliCancel()
	<-cliDone
	cancel()
	<-srvDone
}

func TestProportionalScreenRectsEdgeCrossing(t *testing.T) {
	// 4K PC (3840x2160) on left + 2K Mac (2560x1440) on right, bottom-aligned (Y=720..2160).
	pcBounds := protocol.Rect{X: 0, Y: 0, W: 3840, H: 2160}
	macBounds := protocol.Rect{X: 0, Y: 0, W: 2560, H: 1440}
	layout := share.Layout{
		Primary: "pc",
		Screens: map[string]share.Cell{
			"pc":  {Column: 0, Row: 0},
			"mac": {Column: 1, Row: 0},
		},
		Rects: map[string]share.ScreenRect{
			"pc":  {X: 0, Y: 0, W: 3840, H: 2160},
			"mac": {X: 3840, Y: 720, W: 2560, H: 1440},
		},
	}
	if err := layout.Validate(); err != nil {
		t.Fatalf("layout.Validate failed: %v", err)
	}

	dev := newFakeDesktop()
	dev.bounds = pcBounds
	node := NewNode(Options{
		LocalName: "pc",
		Layout:    layout,
		Routing:   DefaultRouting("pc", "mac"),
		Device:    dev,
	})
	node.peers["mac"] = &remotePeer{
		info:  PeerInfo{Name: "mac", Connected: true},
		rect:  macBounds,
		queue: newPeerQueue(),
	}

	// 1. Hitting PC's right edge at Y=300 (above Mac's Y=720) must NOT cross!
	dTop := node.handleInput(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 3839, Y: 300}})
	if dTop.CapturePointer || node.Snapshot().PointerFocus != "pc" {
		t.Fatalf("expected non-touching top-right of 4K screen to block crossing, got decision=%+v focus=%s", dTop, node.Snapshot().PointerFocus)
	}

	// 2. Hitting PC's right edge at Y=1440 (exact vertical middle of Mac's 720..2160 span) MUST cross to Mac's Y≈720!
	dMid := node.handleInput(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 3839, Y: 1440}})
	if !dMid.CapturePointer || node.Snapshot().PointerFocus != "mac" {
		t.Fatalf("expected shared segment at Y=1440 to cross to mac, got decision=%+v focus=%s", dMid, node.Snapshot().PointerFocus)
	}
	if node.pointerPos.X != 1 || node.pointerPos.Y < 718 || node.pointerPos.Y > 722 {
		t.Fatalf("expected proportional landing near (1, 720) on 2K mac, got %+v", node.pointerPos)
	}

	// 3. Crossing back left from Mac's top-left (0, 0) MUST land near PC's (3838, 720)!
	node.pointerPos = protocol.Point{X: 1, Y: 0}
	dBack := node.handleInput(protocol.Event{Kind: protocol.Relative, Point: protocol.Point{X: -5, Y: 0}})
	if !dBack.Warp || node.Snapshot().PointerFocus != "pc" {
		t.Fatalf("expected crossing back left from mac to pc, got decision=%+v focus=%s", dBack, node.Snapshot().PointerFocus)
	}
	if dBack.Point.X != 3838 || dBack.Point.Y < 718 || dBack.Point.Y > 722 {
		t.Fatalf("expected return landing near (3838, 720) on 4K pc, got %+v", dBack.Point)
	}

	// 4. Verify ResolveRects preserves bottom-alignment when Mac's resolution changes to 1920x1080!
	resized := layout.ResolveRects(map[string][2]int{
		"pc":  {3840, 2160},
		"mac": {1920, 1080},
	})
	if got := resized["mac"]; got.X != 3840 || got.Y != 1080 || got.W != 1920 || got.H != 1080 {
		t.Fatalf("expected bottom-aligned 1080p rect at (3840, 1080, 1920, 1080), got %+v", got)
	}
}

func TestCrossDeviceTouchpadGestureRouting(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	winCRT, winKey, winPins := makeCert(t, "windows")
	macCRT, macKey, macPins := makeCert(t, "macbook")
	srvTLS, err := transport.ServerConfig(winCRT, winKey, macPins, false)
	if err != nil {
		t.Fatal(err)
	}
	cliTLS, err := transport.ClientConfig(macCRT, macKey, winPins)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	layout := share.Layout{
		Primary: "windows",
		Screens: map[string]share.Cell{"windows": {Column: 0}, "macbook": {Column: 1}},
	}
	winDev, macDev := newFakeDesktop(), newFakeDesktop()
	logger := log.New(io.Discard, "", 0)

	winNode := NewNode(Options{
		LocalName: "windows", Layout: layout, Routing: DefaultRouting("windows", "macbook"),
		Device: winDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})
	macNode := NewNode(Options{
		LocalName: "macbook", Layout: layout, Routing: DefaultRouting("macbook", "windows"),
		Device: macDev, AudioEngine: &fakeAudio{}, Logger: logger,
	})

	srvDone := make(chan error, 1)
	go func() { srvDone <- winNode.Serve(ctx, tls.NewListener(listener, srvTLS)) }()
	cliCtx, cliCancel := context.WithCancel(ctx)
	cliDone := make(chan error, 1)
	go func() { cliDone <- macNode.Connect(cliCtx, listener.Addr().String(), cliTLS, false) }()

	deadline := time.Now().Add(3 * time.Second)
	for !winNode.Snapshot().Peers["macbook"].Connected || !macNode.Snapshot().Peers["windows"].Connected {
		if time.Now().After(deadline) {
			t.Fatal("peers failed to connect")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Windows still controls the pointer after crossing onto the Mac.
	winDev.events <- protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 1919, Y: 540}}
	waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool { return e.Kind == protocol.Move })
	if s := macNode.Snapshot(); s.ActivePointer != "windows" || s.PointerFocus != "macbook" {
		t.Fatalf("wrong gesture destination after crossing: %+v", s)
	}
	// Two-finger scrolling and both swipe sizes go to the same screen.
	for _, step := range []struct{ input, want protocol.Event }{
		{protocol.Event{Kind: protocol.Wheel, Point: protocol.Point{Y: -120}}, protocol.Event{Kind: protocol.Wheel, Point: protocol.Point{Y: -120}}},
		{protocol.Event{Kind: protocol.Gesture, Key: protocol.GestureSwipeUp3, Local: true}, protocol.Event{Kind: protocol.Gesture, Key: protocol.GestureActionMissionControl}},
		{protocol.Event{Kind: protocol.Gesture, Key: protocol.GestureSwipeLeft4, Local: true}, protocol.Event{Kind: protocol.Gesture, Key: protocol.GestureActionSpaceNext}},
	} {
		winDev.events <- step.input
		got := waitEvent(t, ctx, macDev.injected, func(e protocol.Event) bool {
			return e.Kind == protocol.Gesture || e.Kind == protocol.Wheel
		})
		if got != step.want {
			t.Fatalf("Mac received %+v after %+v, want %+v", got, step.input, step.want)
		}
	}
	if winNode.Snapshot().ActivePointer != "windows" || macNode.Snapshot().ActivePointer != "windows" {
		t.Fatal("scrolling or swiping changed the active pointer")
	}

	// Change the mapping, take over on Mac and cross back to Windows.
	r := winNode.Snapshot().Routing
	r.Gestures.SwipeUp3 = "switch_app"
	winNode.SetRouting(r)
	macDev.events <- protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 0, Y: 540}}
	waitEvent(t, ctx, winDev.injected, func(e protocol.Event) bool { return e.Kind == protocol.Move })
	syncDeadline := time.Now().Add(2 * time.Second)
	for macNode.Snapshot().Routing.Gestures.SwipeUp3 != "switch_app" {
		if time.Now().After(syncDeadline) {
			t.Fatalf("gesture config / focus never synced to mac: %+v", macNode.Snapshot())
		}
		time.Sleep(10 * time.Millisecond)
	}

	if s := winNode.Snapshot(); s.ActivePointer != "macbook" || s.PointerFocus != "windows" {
		t.Fatalf("wrong gesture destination on return: %+v", s)
	}
	macDev.events <- protocol.Event{Kind: protocol.Gesture, Key: protocol.GestureSwipeUp4, Local: true}
	waitEvent(t, ctx, winDev.injected, func(e protocol.Event) bool {
		return e.Kind == protocol.Gesture && e.Key == protocol.GestureActionSwitchApp
	})
	if winNode.Snapshot().ActivePointer != "macbook" || macNode.Snapshot().ActivePointer != "macbook" {
		t.Fatal("swiping changed the active pointer")
	}

	cliCancel()
	<-cliDone
	cancel()
	<-srvDone
}

func waitEvent(t *testing.T, ctx context.Context, ch <-chan protocol.Event, match func(protocol.Event) bool) protocol.Event {
	t.Helper()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("timed out waiting for event")
			return protocol.Event{}
		case e := <-ch:
			if match(e) {
				return e
			}
		}
	}
}
