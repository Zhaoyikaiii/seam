// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"seam/internal/audio"
	"seam/internal/desktop"
	"seam/internal/protocol"
	"seam/internal/share"
	"seam/internal/transport"
)

const (
	handshakeTimeout  = 8 * time.Second
	approvalTimeout   = 45 * time.Second
	heartbeatInterval = time.Second
	heartbeatTimeout  = 15 * time.Second
	inputTimeout      = 3 * heartbeatInterval
	writeTimeout      = 3 * time.Second
)

// ErrLinkTimeout is returned only for an established, unresponsive session.
var ErrLinkTimeout = errors.New("设备响应超时，已停止转发输入")

type PairRequest struct {
	Name        string
	OS          string
	Address     string
	Fingerprint string
	Bounds      protocol.Rect
}

// Authorizer validates an incoming peer before entering a live session.
// If user confirmation is required, call onWait() before blocking so the remote initiator
// can display a "waiting for acceptance" status.
type Authorizer func(ctx context.Context, req PairRequest, onWait func()) bool

type DialCallbacks struct {
	ExpectApproval bool
	OnWait         func(name, osName, fingerprint string)
	OnAccepted     func(name, osName, fingerprint string)
}

var edgeSteps = [4]share.Cell{
	{Column: -1, Row: 0},
	{Column: 1, Row: 0},
	{Column: 0, Row: -1},
	{Column: 0, Row: 1},
}

type Observer struct {
	OnWinKeys func(fingerprint string)
	OnPeer    func(PeerInfo)
	OnRouting func(RoutingState, string, string)
	OnLayout  func(share.Layout, string)
	OnPanel   func()
	OnPhase   func(phase string, err error)
}

type remotePeer struct {
	micEnabled    bool
	micShared     bool
	micDevices    audio.MicrophoneDevices
	micReady      uint32
	info          PeerInfo
	fingerprint   string
	rect          protocol.Rect
	pointerDeltas bool
	clip          *clipboardLink
	pingSent      time.Duration
	lastReply     time.Time
	rtt           time.Duration
	queue         *peerQueue
	cancel        context.CancelFunc
}

type Node struct {
	localName   string
	layout      share.Layout
	cells       map[share.Cell]string
	device      desktop.Desktop
	audioEngine audio.Engine
	audioCaps   audio.Capabilities
	clipboard   bool
	logger      *log.Logger
	observer    Observer
	authorizer  Authorizer

	mu             sync.Mutex
	routing        RoutingState
	presets        []Preset
	layoutPresets  []LayoutPreset
	activeLayoutID string
	keymap         Keymap
	panelShortcut  string
	leaderActive   bool
	leaderTokens   []string
	leaderUntil    time.Time
	peers          map[string]*remotePeer
	pointerFocus   string
	activePointer  string
	cursor         sharedCursor
	pointerPos     protocol.Point // sender-side position for peers without pointerDeltas
	restorePos     protocol.Point
	pressedKeys    map[uint16]struct{}
	macKeys        desktop.MacShortcutState
	legacyButtons  map[uint16]struct{}

	mixer           *audio.Mixer
	mic             microphone
	audioSeq        atomic.Uint32
	audioCtx        context.Context
	captureCancel   context.CancelFunc
	captureActive   bool
	captureMuted    bool
	macStreamCancel context.CancelFunc
	macMuted        bool
	renderCancel    context.CancelFunc
	renderActive    bool
}

type Options struct {
	LocalName      string
	Layout         share.Layout
	LayoutPresets  []LayoutPreset
	ActiveLayoutID string
	Routing        RoutingState
	Presets        []Preset
	Keymap         Keymap
	PanelShortcut  string
	Device         desktop.Desktop
	AudioEngine    audio.Engine
	Clipboard      bool
	Logger         *log.Logger
	Observer       Observer
	Authorizer     Authorizer
}

func NewNode(opts Options) *Node {
	if opts.Logger == nil {
		opts.Logger = log.New(io.Discard, "", 0)
	}
	if opts.AudioEngine == nil {
		opts.AudioEngine = audio.NewEngine()
	}
	cells := make(map[share.Cell]string, len(opts.Layout.Screens))
	for name, cell := range opts.Layout.Screens {
		cells[cell] = name
	}
	routing := opts.Routing.Clone()
	if routing.Pointer.Source == "" {
		routing.Pointer.Source = RouteAny
	}
	if routing.Pointer.Target == "" {
		routing.Pointer.Target = RouteEdge
	}
	if routing.Keyboard.Source == "" {
		routing.Keyboard.Source = RouteAny
	}
	if routing.Keyboard.Target == "" {
		routing.Keyboard.Target = RouteFollow
	}
	if routing.Revision == 0 {
		routing.Revision = 1
	}
	presets := make([]Preset, len(opts.Presets))
	for i, p := range opts.Presets {
		presets[i] = p.Clone()
	}
	layoutPresets := make([]LayoutPreset, len(opts.LayoutPresets))
	for i, lp := range opts.LayoutPresets {
		layoutPresets[i] = lp.Clone()
	}
	km := opts.Keymap.Clone().WithDefaults(opts.LocalName, FirstRemote(opts.Layout, opts.LocalName))
	panelSC := NormalizeChord(opts.PanelShortcut)
	if panelSC == "" {
		panelSC = DefaultPanelShortcut()
	}
	return &Node{
		localName:      opts.LocalName,
		layout:         CloneLayout(opts.Layout),
		cells:          cells,
		device:         opts.Device,
		audioEngine:    opts.AudioEngine,
		audioCaps:      audio.Probe(),
		clipboard:      opts.Clipboard,
		logger:         opts.Logger,
		observer:       opts.Observer,
		authorizer:     opts.Authorizer,
		routing:        routing,
		presets:        presets,
		layoutPresets:  layoutPresets,
		activeLayoutID: opts.ActiveLayoutID,
		keymap:         km,
		panelShortcut:  panelSC,
		peers:          make(map[string]*remotePeer),
		pointerFocus:   opts.LocalName,
		restorePos:     opts.Device.Bounds().Center(),
		pressedKeys:    make(map[uint16]struct{}),
		legacyButtons:  make(map[uint16]struct{}),
		mixer:          audio.NewMixer(),
	}
}

func (n *Node) Snapshot() Snapshot {
	n.mu.Lock()
	defer n.mu.Unlock()
	peers := make(map[string]PeerInfo, len(n.peers))
	for name, p := range n.peers {
		info := p.info
		info.RTTMillis = -1
		age := time.Since(p.lastReply)
		info.Stalled = p.pointerDeltas && !p.lastReply.IsZero() && age >= 2*heartbeatInterval
		if p.micEnabled && !info.Stalled {
			info.Microphone = p.micDevices.Input
			info.MicOutput = p.micDevices.Output
			info.MicEnabled = true
		}
		if !info.Stalled && p.rtt > 0 && age < 4*heartbeatInterval {
			info.RTTMillis = float64(p.rtt) / float64(time.Millisecond)
		}
		peers[name] = info
	}
	leader := LeaderState{}
	if n.leaderActive && time.Now().Before(n.leaderUntil) {
		leader = LeaderState{
			Active: true,
			Prefix: strings.Join(n.leaderTokens, " "),
			Hints:  n.keymap.LeaderHints(n.leaderTokens),
		}
	}
	return Snapshot{
		LocalName:      n.localName,
		Routing:        n.routing.Clone(),
		Layout:         CloneLayout(n.layout),
		ActiveLayoutID: n.activeLayoutID,
		PointerFocus:   n.effectivePointerTargetLocked(),
		ActivePointer:  n.activePointerLocked(),
		KeyboardFocus:  n.effectiveKeyboardTargetLocked(),
		Peers:          peers,
		Microphone:     n.microphoneStatusLocked(),
		Audio: AudioMetrics{
			Active:    n.captureActive || n.renderActive,
			Capturing: n.captureActive,
			Rendering: n.renderActive,
			Level:     n.mixer.Level(),
			Note:      n.audioCaps.Note,
		},
		Leader: leader,
	}
}

func (n *Node) SetPresets(presets []Preset) {
	n.mu.Lock()
	n.presets = make([]Preset, len(presets))
	for i, p := range presets {
		n.presets[i] = p.Clone()
	}
	n.mu.Unlock()
}

func (n *Node) SetKeymap(km Keymap) {
	n.mu.Lock()
	c := km.Clone()
	c.Clean()
	if c.MacShortcuts != n.keymap.MacShortcuts {
		if target, ok := n.shouldCaptureKeyboardLocked(); ok {
			n.macKeys.Reset(n.peers[target].sendKey)
		}
	}
	n.keymap = c
	n.leaderActive = false
	n.leaderTokens = nil
	n.mu.Unlock()
	n.device.Wake()
}

func (n *Node) SetPanelShortcut(chord string) {
	n.mu.Lock()
	if norm := NormalizeChord(chord); norm != "" {
		n.panelShortcut = norm
	}
	n.mu.Unlock()
}

func (n *Node) SetLayoutPresets(presets []LayoutPreset) {
	n.mu.Lock()
	n.layoutPresets = make([]LayoutPreset, len(presets))
	for i, lp := range presets {
		n.layoutPresets[i] = lp.Clone()
	}
	n.mu.Unlock()
}

func (n *Node) UpdateLayout(layout share.Layout) {
	n.UpdateLayoutWithID(layout, "")
}

func (n *Node) UpdateLayoutWithID(layout share.Layout, activeID string) {
	n.mu.Lock()
	snap := n.applyLayoutLocked(layout, activeID, true)
	cb := n.observer.OnLayout
	n.mu.Unlock()
	if cb != nil {
		cb(snap, activeID)
	}
}

func (n *Node) ApplyLayoutPreset(id string) (share.Layout, bool) {
	n.mu.Lock()
	for i := range n.layoutPresets {
		if n.layoutPresets[i].ID == id {
			snap := n.applyLayoutLocked(n.layoutPresets[i].Layout, id, true)
			cb := n.observer.OnLayout
			n.mu.Unlock()
			if cb != nil {
				cb(snap, id)
			}
			return snap, true
		}
	}
	cur := CloneLayout(n.layout)
	n.mu.Unlock()
	return cur, false
}

func (n *Node) applyLayoutLocked(layout share.Layout, activeID string, broadcast bool) share.Layout {
	n.layout = CloneLayout(layout)
	n.activeLayoutID = activeID
	n.cells = make(map[share.Cell]string, len(layout.Screens))
	for name, cell := range layout.Screens {
		n.cells[cell] = name
	}
	if broadcast {
		if body, err := encodeLayout(layoutPayload{ActiveID: activeID, Layout: n.layout}); err == nil {
			for _, p := range n.peers {
				p.queue.pushCtrl(codeLayout, body)
			}
		}
	}
	return CloneLayout(n.layout)
}

func (n *Node) SetClipboard(enabled bool) {
	n.mu.Lock()
	if n.clipboard != enabled {
		n.clipboard = enabled
		for _, p := range n.peers {
			if p.clip != nil {
				p.advertiseClipboard(enabled)
				p.resetClipboard()
			}
		}
	}
	n.mu.Unlock()
}

func (n *Node) DisconnectPeer(name string) {
	n.mu.Lock()
	p := n.peers[name]
	n.mu.Unlock()
	if p != nil && p.cancel != nil {
		p.cancel()
	}
}

func (n *Node) DisconnectAll() {
	n.mu.Lock()
	run := n.mic.run
	n.resetMicrophoneLocked()
	cancels := make([]context.CancelFunc, 0, len(n.peers))
	for _, p := range n.peers {
		if p.cancel != nil {
			cancels = append(cancels, p.cancel)
		}
	}
	n.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	if run != nil && run.mixer != nil {
		<-run.done
	}
}

// DialPeer opens a bidirectional peer link to addr while this node is already running.
func (n *Node) DialPeer(ctx context.Context, address string, tlsCfg *tls.Config, cb DialCallbacks) error {
	dialer := &net.Dialer{Timeout: handshakeTimeout}
	var conn net.Conn
	var err error
	if tlsCfg == nil {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	} else {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return err
	}
	return n.runPeerSession(ctx, conn, false, cb)
}

// ExecuteBinding runs any configured KeyBinding action live and broadcasts routing changes.
func (n *Node) ExecuteBinding(b KeyBinding) RoutingState {
	n.mu.Lock()
	n.executeActionLocked(b)
	cur := n.routing.Clone()
	n.mu.Unlock()
	n.device.Wake()
	return cur
}

// SetRouting updates routing live without disconnecting peers and syncs across all peers.
func (n *Node) SetRouting(next RoutingState) RoutingState {
	n.mu.Lock()
	applied := n.applyRoutingLocked(next, true)
	n.mu.Unlock()
	n.device.Wake()
	return applied
}

func (n *Node) ApplyPreset(id string) (RoutingState, bool) {
	n.mu.Lock()
	var found *Preset
	for i := range n.presets {
		if n.presets[i].ID == id {
			found = &n.presets[i]
			break
		}
	}
	if found == nil {
		cur := n.routing.Clone()
		n.mu.Unlock()
		return cur, false
	}
	next := RoutingState{
		Pointer:  found.Pointer,
		Keyboard: found.Keyboard,
		Audio:    found.Audio,
		Gestures: n.routing.Gestures,
		PresetID: found.ID,
		Revision: n.routing.Revision + 1,
	}
	applied := n.applyRoutingLocked(next, true)
	n.mu.Unlock()
	n.device.Wake()
	return applied, true
}

// CycleChannel cycles target for "pointer", "keyboard", or "audio".
func (n *Node) CycleChannel(channel string) RoutingState {
	n.mu.Lock()
	next := n.cycleChannelLocked(channel)
	n.mu.Unlock()
	n.device.Wake()
	return next
}

func (n *Node) cycleChannelLocked(channel string) RoutingState {
	peers := n.sortedPeerNamesLocked()
	next := n.routing.Clone()
	next.PresetID = ""
	next.Revision++

	switch channel {
	case "pointer":
		options := append([]string{n.localName}, peers...)
		options = append(options, RouteEdge)
		next.Pointer.Target = nextOption(options, next.Pointer.Target)
		if next.Pointer.Source == "" {
			next.Pointer.Source = RouteAny
		}
	case "keyboard":
		options := append([]string{n.localName}, peers...)
		options = append(options, RouteFollow)
		next.Keyboard.Target = nextOption(options, next.Keyboard.Target)
		if next.Keyboard.Source == "" {
			next.Keyboard.Source = RouteAny
		}
	case "audio":
		if !next.Audio.Enabled {
			next.Audio.Enabled = true
			if next.Audio.Target == "" {
				next.Audio.Target = n.localName
			}
			if len(next.Audio.Sources) == 0 && len(peers) > 0 {
				next.Audio.Sources = []string{peers[0]}
			}
		} else if len(peers) > 0 {
			targets := append([]string{n.localName}, peers...)
			idx := slices.Index(targets, next.Audio.Target)
			if idx == len(targets)-1 {
				next.Audio.Enabled = false
			} else {
				target := targets[(idx+1)%len(targets)]
				next.Audio.Target = target
				// Stream all devices other than the chosen playback target.
				all := append([]string{n.localName}, peers...)
				var sources []string
				for _, name := range all {
					if name != target {
						sources = append(sources, name)
					}
				}
				next.Audio.Sources = sources
			}
		} else {
			next.Audio.Enabled = false
		}
	}
	return n.applyRoutingLocked(next, true)
}

func nextOption(options []string, current string) string {
	if len(options) == 0 {
		return current
	}
	idx := slices.Index(options, current)
	if idx < 0 {
		return options[0]
	}
	return options[(idx+1)%len(options)]
}

func (n *Node) sortedPeerNamesLocked() []string {
	names := make([]string, 0, len(n.peers))
	for name := range n.peers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func (n *Node) applyRoutingLocked(next RoutingState, broadcast bool) RoutingState {
	if next.Revision <= n.routing.Revision {
		next.Revision = n.routing.Revision + 1
	}
	prevPtrTarget := n.effectivePointerTargetLocked()
	prevKeyTarget, _ := n.shouldCaptureKeyboardLocked()
	pointerRouteChanged := next.Pointer != n.routing.Pointer
	sourceChanged := next.Pointer.Source != n.routing.Pointer.Source

	n.routing = next.Clone()
	if n.routing.Pointer.Target != RouteEdge {
		if n.routing.Pointer.Target == n.localName || n.peers[n.routing.Pointer.Target] != nil {
			n.pointerFocus = n.routing.Pointer.Target
		} else {
			n.pointerFocus = n.localName
		}
	} else {
		// Keep an unclaimed shared cursor local until the first physical movement.
		if n.routing.Pointer.Source != "" && n.routing.Pointer.Source != RouteAny &&
			(n.routing.Pointer.Source == n.localName || n.peers[n.routing.Pointer.Source] != nil) &&
			(n.pointerFocus == "" || (n.pointerFocus != n.localName && n.peers[n.pointerFocus] == nil)) {
			n.pointerFocus = n.routing.Pointer.Source
		} else if n.pointerFocus != "" && n.pointerFocus != n.localName && n.peers[n.pointerFocus] == nil {
			n.pointerFocus = n.localName
		}
	}

	nextPtrTarget := n.effectivePointerTargetLocked()
	nextKeyTarget := n.effectiveKeyboardTargetLocked()
	pointerChanged := prevPtrTarget != nextPtrTarget || sourceChanged
	if pointerChanged {
		n.cursor = sharedCursor{}
		n.activePointer = ""
	}

	// Release held inputs cleanly when switching targets away from a peer.
	if pointerChanged && prevPtrTarget != n.localName {
		if p := n.peers[prevPtrTarget]; p != nil {
			p.queue.pushInput(codePointer, encodeEventBody(protocol.Event{Kind: protocol.Leave}))
		}
		clear(n.legacyButtons)
	}
	if target, _ := n.shouldCaptureKeyboardLocked(); prevKeyTarget != "" && target != prevKeyTarget {
		n.releaseKeyboardLocked(prevKeyTarget)
	}
	if nextPtrTarget != n.localName && pointerChanged {
		if p := n.peers[nextPtrTarget]; p != nil && !p.pointerDeltas {
			n.pointerPos = p.rect.Center()
			p.queue.pushInput(codePointer, encodeEventBody(protocol.Event{Kind: protocol.Enter, Point: n.pointerPos}))
		}
	}

	if broadcast {
		if body, err := encodeRoute(n.routing); err == nil {
			for _, p := range n.peers {
				p.queue.pushCtrl(codeRoute, body)
			}
		}
		// An unrelated settings update must not overwrite an in-flight
		// crossing with this node's previous view of the focused screen.
		if pointerRouteChanged && n.routing.Pointer.Target == RouteEdge && (n.routing.Pointer.Source == n.localName || n.routing.Pointer.Source == RouteAny) {
			n.broadcastFocusLocked()
		}
	}

	n.reconcileAudioLocked()
	n.reconcileMicrophoneLocked()
	if n.observer.OnRouting != nil {
		n.observer.OnRouting(n.routing.Clone(), nextPtrTarget, nextKeyTarget)
	}
	return n.routing.Clone()
}

func (n *Node) effectivePointerTargetLocked() string {
	t := n.routing.Pointer.Target
	if t == "" || t == n.localName {
		return n.localName
	}
	if t == RouteEdge {
		if n.pointerFocus != n.localName && n.peers[n.pointerFocus] != nil {
			return n.pointerFocus
		}
		return n.localName
	}
	if n.peers[t] != nil {
		return t
	}
	return n.localName
}

func (n *Node) effectiveKeyboardTargetLocked() string {
	t := n.routing.Keyboard.Target
	if t == "" || t == RouteFollow {
		return n.effectivePointerTargetLocked()
	}
	if t == n.localName {
		return n.localName
	}
	if n.peers[t] != nil {
		return t
	}
	return n.localName
}

func (n *Node) shouldCapturePointerLocked() (string, bool) {
	src := n.routing.Pointer.Source
	if src == RouteOff || (src != "" && src != RouteAny && src != n.localName) {
		return "", false
	}
	target := n.effectivePointerTargetLocked()
	if target == n.localName {
		return "", false
	}
	return target, true
}

func (n *Node) shouldCaptureKeyboardLocked() (string, bool) {
	src := n.routing.Keyboard.Source
	if src == RouteOff || (src != "" && src != RouteAny && src != n.localName) {
		return "", false
	}
	target := n.effectiveKeyboardTargetLocked()
	if target == n.localName {
		return "", false
	}
	return target, true
}

func (n *Node) decisionLocked() desktop.Decision {
	_, ptr := n.shouldCapturePointerLocked()
	_, key := n.shouldCaptureKeyboardLocked()
	pending := n.leaderActive && time.Now().Before(n.leaderUntil)
	observe := !ptr && n.routing.Pointer.Source == RouteAny && len(n.peers) > 0
	shortcuts := n.keymap.MacShortcuts
	if n.observer.OnWinKeys != nil {
		// The bundled helper owns both local and forwarded shortcut settings.
		shortcuts.Enabled = false
	}
	return desktop.Decision{
		CapturePointer: ptr, CaptureKeyboard: key,
		CaptureSwipes:  ptr && key && n.routing.Gestures.Enabled,
		ObservePointer: observe, LeaderPending: pending,
		MacShortcuts: shortcuts,
	}
}

// Serve runs the node as a TLS listener accepting bidirectional peers.
func (n *Node) Serve(ctx context.Context, listener net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n.mu.Lock()
	n.audioCtx = ctx
	n.reconcileAudioLocked()
	n.mu.Unlock()
	defer n.stopAudio()
	go n.monitorMicrophones(ctx)

	acceptDone := make(chan error, 1)
	go func() {
		acceptDone <- n.acceptLoop(ctx, listener)
		cancel()
	}()

	err := n.device.Capture(ctx, n.handleInput)
	cancel()
	acceptErr := <-acceptDone
	return errors.Join(err, acceptErr)
}

// Connect runs the node dialing a remote peer (with optional reconnect) and bidirectional routing.
func (n *Node) Connect(ctx context.Context, address string, tlsCfg *tls.Config, reconnect bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n.mu.Lock()
	n.audioCtx = ctx
	n.reconcileAudioLocked()
	n.mu.Unlock()
	defer n.stopAudio()
	go n.monitorMicrophones(ctx)

	dialDone := make(chan error, 1)
	go func() {
		dialDone <- n.dialLoop(ctx, address, tlsCfg, reconnect)
		cancel()
	}()

	err := n.device.Capture(ctx, n.handleInput)
	cancel()
	dialErr := <-dialDone
	return errors.Join(err, dialErr)
}

func (n *Node) acceptLoop(parent context.Context, listener net.Listener) error {
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := n.runPeerSession(ctx, conn, true, DialCallbacks{}); err != nil && !errors.Is(err, io.EOF) && ctx.Err() == nil {
				n.logger.Printf("peer %s: %v", conn.RemoteAddr(), err)
			}
		}()
	}
}

func (n *Node) dialLoop(ctx context.Context, address string, tlsCfg *tls.Config, reconnect bool) error {
	for delay := time.Second; ; delay = min(delay*2, 10*time.Second) {
		start := time.Now()
		if n.observer.OnPhase != nil {
			n.observer.OnPhase("connecting", nil)
		}
		err := n.dialOnce(ctx, address, tlsCfg)
		if ctx.Err() != nil {
			return nil
		}
		if !reconnect {
			return err
		}
		if time.Since(start) > heartbeatTimeout {
			delay = time.Second
		}
		if n.observer.OnPhase != nil {
			n.observer.OnPhase("retrying", err)
		}
		n.logger.Printf("connection ended (%v); retrying in %s", err, delay)
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil
		}
	}
}

func (n *Node) dialOnce(ctx context.Context, address string, tlsCfg *tls.Config) error {
	dialer := &net.Dialer{Timeout: handshakeTimeout}
	var conn net.Conn
	var err error
	if tlsCfg == nil {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	} else {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return err
	}
	return n.runPeerSession(ctx, conn, false, DialCallbacks{})
}

func (n *Node) runPeerSession(parent context.Context, conn net.Conn, isServer bool, cb DialCallbacks) error {
	ctx, endSession := context.WithCancelCause(parent)
	cancel := func() { endSession(context.Canceled) }
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stop()
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return err
	}
	reader, writer := protocol.NewReader(conn), protocol.NewWriter(conn)

	_, tracksCursor := n.device.(desktop.PointerLocator)
	clip, sharesClipboard := n.device.(desktop.SharedClipboard)
	_, supportsMic := n.audioEngine.(audio.MicrophoneProbe)
	localHello := helloPayload{
		Version:         ProtocolVersion,
		Name:            n.localName,
		OS:              runtime.GOOS,
		Bounds:          n.device.Bounds(),
		PointerDeltas:   tracksCursor,
		SharedClipboard: sharesClipboard,
		WinKeys:         n.observer.OnWinKeys != nil,
		AudioCapture:    n.audioCaps.Capture,
		AudioRender:     n.audioCaps.Render,
		MicFollow:       supportsMic,
	}
	helloBytes, err := encodeHello(localHello)
	if err != nil {
		return err
	}
	if isServer {
		if err := writer.Write(codeHello, helloBytes); err != nil {
			return err
		}
	}
	raw, err := reader.Next(8192)
	if err != nil {
		return err
	}
	code, body := protocol.Parts(raw)
	if code != codeHello {
		return fmt.Errorf("%w: expected %s, got %s", errBadFrame, codeHello, code)
	}
	remoteHello, err := decodeHello(body)
	if err != nil {
		return err
	}
	if !isServer {
		if err := writer.Write(codeHello, helloBytes); err != nil {
			return err
		}
	}
	if remoteHello.Name == n.localName {
		return fmt.Errorf("设备名称 %q 与本机冲突", remoteHello.Name)
	}
	remoteFP := transport.PeerFingerprint(conn)

	// Optional 1-click pairing approval handshake.
	if isServer && n.authorizer != nil {
		if err := conn.SetDeadline(time.Now().Add(approvalTimeout)); err != nil {
			return err
		}
		req := PairRequest{
			Name:        remoteHello.Name,
			OS:          remoteHello.OS,
			Address:     conn.RemoteAddr().String(),
			Fingerprint: remoteFP,
			Bounds:      remoteHello.Bounds,
		}
		accepted := n.authorizer(ctx, req, func() {
			_ = writer.Write(codePairWait, nil)
		})
		if !accepted {
			_ = writer.Write(codePairReject, nil)
			return errors.New("已拒绝连接请求")
		}
		if err := writer.Write(codePairAccept, nil); err != nil {
			return err
		}
	} else if !isServer && cb.ExpectApproval {
		if err := conn.SetDeadline(time.Now().Add(approvalTimeout)); err != nil {
			return err
		}
		for {
			resp, err := reader.Next(1024)
			if err != nil {
				return fmt.Errorf("等待对端确认超时或断开: %w", err)
			}
			rc, _ := protocol.Parts(resp)
			switch rc {
			case codePairWait:
				if cb.OnWait != nil {
					cb.OnWait(remoteHello.Name, remoteHello.OS, remoteFP)
				}
				continue
			case codePairAccept:
				if cb.OnAccepted != nil {
					cb.OnAccepted(remoteHello.Name, remoteHello.OS, remoteFP)
				}
				goto approved
			case codePairReject:
				return errors.New("对方拒绝了连接请求")
			default:
				goto approved
			}
		}
	}
approved:

	p := &remotePeer{
		micEnabled: remoteFP != "" && localHello.MicFollow && remoteHello.MicFollow,
		info: PeerInfo{
			Name:         remoteHello.Name,
			WinKeys:      remoteHello.OS == "darwin" && remoteHello.WinKeys,
			OS:           remoteHello.OS,
			Width:        remoteHello.Bounds.W,
			Height:       remoteHello.Bounds.H,
			AudioCapture: remoteHello.AudioCapture,
			AudioRender:  remoteHello.AudioRender,
			Connected:    true,
		},
		fingerprint:   remoteFP,
		rect:          remoteHello.Bounds,
		pointerDeltas: localHello.PointerDeltas && remoteHello.PointerDeltas,
		lastReply:     time.Now(),
		queue:         newPeerQueue(),
		cancel:        cancel,
	}

	n.mu.Lock()
	if _, exists := n.peers[p.info.Name]; exists {
		n.mu.Unlock()
		return fmt.Errorf("peer %q already connected", p.info.Name)
	}
	n.peers[p.info.Name] = p
	n.advertiseMicrophonesLocked(p)
	if sharesClipboard && remoteHello.SharedClipboard {
		p.clip = newClipboardLink()
		p.advertiseClipboard(n.clipboard)
	}
	routeBytes, _ := encodeRoute(n.routing)
	p.queue.pushCtrl(codeRoute, routeBytes)
	if isServer {
		if layoutBytes, err := encodeLayout(layoutPayload{ActiveID: n.activeLayoutID, Layout: n.layout}); err == nil {
			p.queue.pushCtrl(codeLayout, layoutBytes)
		}
	}
	if n.routing.Pointer.Target == RouteEdge {
		if n.sharedPointerLocked(p) && len(n.peers) == 1 {
			n.pointerFocus = ""
			n.activePointer = ""
			n.cursor = sharedCursor{}
		} else if n.routing.Pointer.Source == n.localName || (n.sharedPointerLocked(p) && n.pointerFocus != "") {
			p.queue.pushCtrl(codeFocus, []byte(n.pointerFocus))
			if n.sharedPointerLocked(p) && n.activePointer != "" {
				p.queue.pushCtrl(codePointerOwner, []byte(n.activePointer))
			}
		}
	}
	n.reconcileAudioLocked()
	ptrTarget := n.effectivePointerTargetLocked()
	keyTarget := n.effectiveKeyboardTargetLocked()
	curRouting := n.routing.Clone()
	n.mu.Unlock()

	n.device.Wake()
	if n.observer.OnPeer != nil {
		n.observer.OnPeer(p.info)
	}
	if !isServer && n.observer.OnPhase != nil {
		n.observer.OnPhase("connected", nil)
	}
	if n.observer.OnRouting != nil {
		n.observer.OnRouting(curRouting, ptrTarget, keyTarget)
	}
	n.logger.Printf("peer %q (%s) connected", p.info.Name, p.info.OS)

	timedOut := false
	defer func() {
		p.queue.close()
		n.mixer.Remove(p.info.Name)
		n.mu.Lock()
		if target, _ := n.shouldCaptureKeyboardLocked(); target == p.info.Name {
			n.releaseKeyboardLocked(target)
		}
		delete(n.peers, p.info.Name)
		n.dropMicrophonePeerLocked(p)
		if n.activePointer == p.info.Name || n.pointerFocus == p.info.Name || len(n.peers) == 0 {
			n.activePointer = ""
		}
		if n.pointerFocus == p.info.Name || len(n.peers) == 0 {
			n.pointerFocus = n.localName
			clear(n.legacyButtons)
		}
		if n.cursor.owner == p.info.Name || len(n.peers) == 0 {
			n.cursor = sharedCursor{}
		}
		n.reconcileAudioLocked()
		ptrT := n.effectivePointerTargetLocked()
		keyT := n.effectiveKeyboardTargetLocked()
		cur := n.routing.Clone()
		n.mu.Unlock()

		n.device.Wake()
		info := p.info
		info.Connected = false
		info.TimedOut = timedOut
		if n.observer.OnPeer != nil {
			n.observer.OnPeer(info)
		}
		if n.observer.OnRouting != nil {
			n.observer.OnRouting(cur, ptrT, keyT)
		}
		n.logger.Printf("peer %q disconnected", p.info.Name)
	}()

	writeDone := make(chan error, 1)
	go func() {
		err := n.writeLoop(ctx, conn, writer, p)
		endSession(err)
		writeDone <- err
	}()

	if p.clip != nil {
		go n.clipboardLoop(ctx, p, clip)
	}
	readErr := n.readLoop(ctx, conn, reader, p)
	endSession(readErr)
	writeErr := <-writeDone
	// A manual disconnect also forces socket deadlines. Only the
	// original failure should decide whether to reconnect.
	cause := context.Cause(ctx)
	if parent.Err() != nil || errors.Is(cause, context.Canceled) {
		return nil
	}
	var timeout net.Error
	if errors.As(cause, &timeout) && timeout.Timeout() {
		timedOut = true
		return ErrLinkTimeout
	}
	if writeErr != nil && !errors.Is(writeErr, context.Canceled) {
		return writeErr
	}
	if errors.Is(readErr, net.ErrClosed) {
		return nil
	}
	return readErr
}

func (n *Node) writeLoop(ctx context.Context, conn net.Conn, writer *protocol.Writer, p *remotePeer) error {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	buf := make([]byte, 0, 8192)
	var deadline time.Time
	send := func(data []byte) error {
		now := time.Now()
		if deadline.Sub(now) <= time.Second {
			deadline = now.Add(writeTimeout)
			if err := conn.SetWriteDeadline(deadline); err != nil {
				return err
			}
		}
		return writer.Batch(data)
	}
	// Echo a token, measuring the round trip with this process's monotonic
	// clock. Older peers ignore the request and have no latency reading.
	ping := func() error {
		n.mu.Lock()
		sent := probeTime()
		p.pingSent = sent
		n.mu.Unlock()
		var token [8]byte
		protocol.BE.PutUint64(token[:], uint64(sent))
		return send(protocol.Frame(buf[:0], codePing, token[:]))
	}
	if err := ping(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := ping(); err != nil {
				return err
			}
		case <-p.queue.ready:
			for {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				batch, open := p.queue.popBatch(32)
				if !open {
					return errors.New("peer queue closed")
				}
				if len(batch) == 0 {
					break
				}
				buf = buf[:0]
				for _, m := range batch {
					buf = protocol.Frame(buf, m.code, m.body)
				}
				if err := send(buf); err != nil {
					return err
				}
				if len(batch) < 32 {
					break
				}
			}
		}
	}
}

func (n *Node) readLoop(ctx context.Context, conn net.Conn, reader *protocol.Reader, p *remotePeer) error {
	var clipboard clipboardReceiver
	injectedKeys := make(map[uint16]protocol.Event)
	injectedBtns := make(map[uint16]protocol.Event)
	releaseKeys := func() {
		for _, e := range injectedKeys {
			e.Kind = protocol.KeyUp
			e.Mods = 0
			_ = n.device.Inject(e)
		}
		clear(injectedKeys)
	}
	releaseBtns := func() {
		for _, e := range injectedBtns {
			e.Kind = protocol.ButtonUp
			_ = n.device.Inject(e)
		}
		clear(injectedBtns)
	}
	defer func() {
		releaseKeys()
		releaseBtns()
	}()

	// Shared-pointer peers echo probes every second. A stream of input
	// from a peer that no longer receives our events must not keep the
	// mouse captured. Older peers only send a one-way heartbeat.
	deadline := time.Now().Add(heartbeatTimeout)
	if p.pointerDeltas {
		deadline = p.lastReply.Add(inputTimeout)
	}
	for {
		if err := conn.SetReadDeadline(deadline); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		raw, err := reader.Next(protocol.MaxFrame)
		if err != nil {
			return err
		}
		if !p.pointerDeltas {
			deadline = time.Now().Add(heartbeatTimeout)
		}
		code, body := protocol.Parts(raw)
		switch code {
		case codeWinKeys:
			// Only an empty request is allowed. Never accept executable paths,
			// shell commands or arguments from peers.
			if len(body) == 0 && n.observer.OnWinKeys != nil && p.fingerprint != "" {
				n.observer.OnWinKeys(p.fingerprint)
			}
		case codePing:
			if len(body) == 8 {
				p.queue.pushCtrl(codePong, slices.Clone(body))
			}
			continue
		case codePong:
			n.mu.Lock()
			if len(body) == 8 && p.pingSent != 0 && protocol.BE.Uint64(body) == uint64(p.pingSent) {
				p.lastReply = time.Now()
				if p.pointerDeltas {
					deadline = p.lastReply.Add(inputTimeout)
				}
				p.rtt = probeTime() - p.pingSent
				p.pingSent = 0
			}
			n.mu.Unlock()
			continue
		case codeRoute:
			next, err := decodeRoute(body)
			if err != nil {
				return err
			}
			n.mu.Lock()
			if next.Revision > n.routing.Revision {
				pointerRouteChanged := next.Pointer != n.routing.Pointer
				n.applyRoutingLocked(next, false)
				if pointerRouteChanged && n.routing.Pointer.Target == RouteEdge && n.routing.Pointer.Source == n.localName {
					n.broadcastFocusLocked()
				}
				// Forward route update to any other peers (hub relay).
				for name, other := range n.peers {
					if name != p.info.Name {
						other.queue.pushCtrl(codeRoute, slices.Clone(body))
					}
				}
			}
			n.mu.Unlock()
			n.device.Wake()

		case codeLayout:
			lp, err := decodeLayout(body)
			if err != nil {
				continue
			}
			n.mu.Lock()
			snap := n.applyLayoutLocked(lp.Layout, lp.ActiveID, false)
			cb := n.observer.OnLayout
			for name, other := range n.peers {
				if name != p.info.Name {
					other.queue.pushCtrl(codeLayout, slices.Clone(body))
				}
			}
			n.mu.Unlock()
			if cb != nil {
				cb(snap, lp.ActiveID)
			}

		case codePointerOwner:
			owner := string(body)
			n.mu.Lock()
			if n.sharedPointerLocked(p) && n.effectivePointerTargetLocked() == p.info.Name &&
				(owner == n.localName || n.peers[owner] != nil) {
				n.activePointer = owner
			}
			n.mu.Unlock()
		case codeFocus, codePointerStart:
			focus := string(body)
			if focus == "" {
				continue
			}
			n.mu.Lock()
			if code == codePointerStart {
				// Two first movements can pass each other on the wire. Both
				// ends break that one tie by name, never by connection role.
				if !n.sharedPointerLocked(p) || n.routing.Pointer.Target != RouteEdge ||
					focus != p.info.Name || (n.pointerFocus != "" && (n.pointerFocus != n.localName || n.localName < focus)) {
					n.mu.Unlock()
					continue
				}
			}
			if focus == n.localName || n.peers[focus] != nil {
				prevKey := n.effectiveKeyboardTargetLocked()
				if focus != n.pointerFocus {
					n.cursor = sharedCursor{}
				}
				n.pointerFocus = focus
				if code == codePointerStart {
					n.activePointer = focus
				}
				if focus != n.localName {
					if fp := n.peers[focus]; fp != nil && !fp.pointerDeltas {
						n.pointerPos = fp.rect.Center()
					}
				}
				nextKey := n.effectiveKeyboardTargetLocked()
				if prevKey != nextKey && prevKey != n.localName {
					n.releaseKeyboardLocked(prevKey)
				}
				for name, other := range n.peers {
					if name != p.info.Name {
						other.queue.pushCtrl(codeFocus, slices.Clone(body))
					}
				}
				n.notifyFocusLocked()
			}
			n.mu.Unlock()
			n.device.Wake()

		case codePointer:
			e, err := decodeEventBody(body)
			if err != nil {
				return err
			}
			if e.Kind == protocol.Enter || e.Kind == protocol.Leave {
				releaseBtns()
			}
			if e.Kind == protocol.ButtonUp {
				if _, down := injectedBtns[e.ID]; !down {
					continue
				}
				delete(injectedBtns, e.ID)
			}
			e, wake := n.receivePointer(p, e, len(injectedKeys) != 0)
			if wake {
				n.device.Wake()
			}
			if e.Kind != 0 {
				if e.Kind == protocol.ButtonDown {
					injectedBtns[e.ID] = e
				}
				_ = n.device.Inject(e)
			}

		case codeKeyboard:
			e, err := decodeEventBody(body)
			if err != nil {
				return err
			}
			switch e.Kind {
			case protocol.Enter, protocol.Leave:
				releaseKeys()
			case protocol.KeyDown:
				injectedKeys[e.ID] = e
				_ = n.device.Inject(e)
			case protocol.KeyUp:
				if down, ok := injectedKeys[e.ID]; ok {
					e.Key = down.Key
					delete(injectedKeys, e.ID)
					_ = n.device.Inject(e)
				}
			case protocol.KeyRepeat:
				if down, ok := injectedKeys[e.ID]; ok {
					e.Key = down.Key
					e.Count = min(e.Count, 64)
					_ = n.device.Inject(e)
				}
			}

		case codeMicDevices, codeMicControl, codeMicReady, codeMicFrame:
			n.receiveMicrophone(p, code, body)

		case codeAudio:
			pkt, err := audio.DecodePacket(body)
			if err != nil {
				continue
			}
			n.mu.Lock()
			accept := n.routing.Audio.Enabled && n.routing.Audio.Target == n.localName
			n.mu.Unlock()
			if accept {
				n.mixer.Push(p.info.Name, pkt.PCM)
			}

		case codeClipState:
			if p.clip != nil && len(body) == 1 {
				n.mu.Lock()
				p.clip.remote = body[0] == 1
				p.resetClipboard()
				n.mu.Unlock()
				clipboard = clipboardReceiver{}
			}
		case codeClipChunk:
			if p.clip != nil {
				n.receiveClipboard(p, &clipboard, body)
			}
		case codeClipboard:
			n.mu.Lock()
			legacy := n.clipboard && p.clip == nil
			n.mu.Unlock()
			if legacy && protocol.ValidText(string(body)) {
				_ = n.device.WriteClipboard(string(body))
			}
		}
	}
}

func (n *Node) handleInput(e protocol.Event) desktop.Decision {
	n.mu.Lock()
	defer n.mu.Unlock()

	if e.Kind == protocol.Check {
		return n.decisionLocked()
	}
	if e.Kind == protocol.Reset {
		n.leaderActive = false
		n.leaderTokens = nil
		return n.reclaimAllLocked()
	}

	// Expire timed-out Leader sequence cleanly.
	if n.leaderActive && time.Now().After(n.leaderUntil) {
		n.leaderActive = false
		n.leaderTokens = nil
	}

	// A hotkey consumed here never reaches the shortcut mapper.
	switch e.Kind {
	case protocol.KeyDown, protocol.ButtonDown, protocol.Wheel, protocol.Gesture:
		n.macKeys.CancelTap()
	}
	// Handle Leader Key sequences & arbitrary direct hotkeys regardless of local/captured focus.
	if e.Kind == protocol.KeyDown {
		// Always preserve safety escape (Ctrl+Alt+F12 / Cmd+Option+F12) & configured panel launcher.
		hasSystemMods := e.Mods&(protocol.Control|protocol.Alt) == protocol.Control|protocol.Alt ||
			e.Mods&(protocol.Super|protocol.Alt) == protocol.Super|protocol.Alt
		if hasSystemMods && e.Key == protocol.KeyF12 {
			n.resetMicrophoneLocked()
			n.leaderActive = false
			n.leaderTokens = nil
			d := n.reclaimAllLocked()
			d.Consume = true
			return d
		}
		if n.observer.OnPanel != nil && n.panelShortcut != "" && MatchChord(n.panelShortcut, e) {
			n.leaderActive = false
			n.leaderTokens = nil
			d := n.reclaimAllLocked()
			d.Consume = true
			n.observer.OnPanel()
			return d
		}

		// Active Leader Mode: match follow-up sequence tokens.
		if n.leaderActive {
			if e.Key == 0xef1b { // Esc cancels Leader Mode
				n.leaderActive = false
				n.leaderTokens = nil
				d := n.decisionLocked()
				d.Consume = true
				return d
			}
			tok := EventToToken(e.Key)
			if tok == "" {
				// Pure modifier key press while waiting for next token: keep Leader active.
				d := n.decisionLocked()
				d.Consume = true
				return d
			}
			n.leaderTokens = append(n.leaderTokens, tok)
			exact, hasPrefix := n.keymap.MatchLeaderSequence(n.leaderTokens)
			if exact != nil && !hasPrefix {
				n.leaderActive = false
				n.leaderTokens = nil
				d := n.executeActionLocked(*exact)
				d.Consume = true
				return d
			}
			if hasPrefix {
				n.leaderUntil = time.Now().Add(time.Duration(n.keymap.TimeoutMs) * time.Millisecond)
				d := n.decisionLocked()
				d.Consume = true
				return d
			}
			if exact != nil {
				n.leaderActive = false
				n.leaderTokens = nil
				d := n.executeActionLocked(*exact)
				d.Consume = true
				return d
			}
			// No matching sequence: abort Leader Mode cleanly.
			n.leaderActive = false
			n.leaderTokens = nil
			d := n.decisionLocked()
			d.Consume = true
			return d
		}

		// Enter Leader Mode when Leader chord matches.
		if n.keymap.Leader != "" && MatchChord(n.keymap.Leader, e) {
			n.leaderActive = true
			n.leaderTokens = nil
			n.leaderUntil = time.Now().Add(time.Duration(n.keymap.TimeoutMs) * time.Millisecond)
			d := n.decisionLocked()
			d.Consume = true
			return d
		}

		// Match any direct global chord binding.
		for i := range n.keymap.Bindings {
			b := n.keymap.Bindings[i]
			if b.Mode == BindModeChord && MatchChord(b.Sequence, e) {
				d := n.executeActionLocked(b)
				d.Consume = true
				return d
			}
		}
	}

	// A swipe follows the cursor without taking over the pointer.
	if e.Kind == protocol.Gesture {
		return n.handleGestureLocked(e)
	}

	// Non-hotkey local events pass straight through.
	if e.Local {
		return n.decisionLocked()
	}

	switch e.Kind {
	case protocol.Move, protocol.Relative, protocol.ButtonDown, protocol.ButtonUp, protocol.Wheel:
		return n.handlePointerLocked(e)
	case protocol.KeyDown, protocol.KeyUp, protocol.KeyRepeat:
		return n.handleKeyboardLocked(e)
	}
	return n.decisionLocked()
}

func (n *Node) executeActionLocked(b KeyBinding) desktop.Decision {
	switch b.Action {
	case ActionApplyPreset:
		for i := range n.presets {
			if n.presets[i].ID == b.Target {
				p := n.presets[i]
				n.applyRoutingLocked(RoutingState{
					Pointer:  p.Pointer,
					Keyboard: p.Keyboard,
					Audio:    p.Audio,
					Gestures: n.routing.Gestures,
					PresetID: p.ID,
					Revision: n.routing.Revision + 1,
				}, true)
				break
			}
		}
	case ActionApplyLayout:
		for i := range n.layoutPresets {
			if n.layoutPresets[i].ID == b.Target {
				snap := n.applyLayoutLocked(n.layoutPresets[i].Layout, n.layoutPresets[i].ID, true)
				if cb := n.observer.OnLayout; cb != nil {
					id := n.layoutPresets[i].ID
					go cb(snap, id)
				}
				break
			}
		}
	case ActionSetPointer:
		next := n.routing.Clone()
		if b.Source != "" {
			next.Pointer.Source = b.Source
		}
		if b.Target != "" {
			next.Pointer.Target = b.Target
		}
		next.PresetID = ""
		next.Revision++
		n.applyRoutingLocked(next, true)
	case ActionSetKeyboard:
		next := n.routing.Clone()
		if b.Source != "" {
			next.Keyboard.Source = b.Source
		}
		if b.Target != "" {
			next.Keyboard.Target = b.Target
		}
		next.PresetID = ""
		next.Revision++
		n.applyRoutingLocked(next, true)
	case ActionSetAudio:
		next := n.routing.Clone()
		if b.Target == "off" || b.Target == "" {
			next.Audio.Enabled = false
		} else {
			next.Audio.Enabled = true
			next.Audio.Target = b.Target
			all := append([]string{n.localName}, n.sortedPeerNamesLocked()...)
			var srcs []string
			for _, name := range all {
				if name != b.Target {
					srcs = append(srcs, name)
				}
			}
			next.Audio.Sources = srcs
		}
		next.PresetID = ""
		next.Revision++
		n.applyRoutingLocked(next, true)
	case ActionCyclePointer:
		n.cycleChannelLocked("pointer")
	case ActionCycleKeyboard:
		n.cycleChannelLocked("keyboard")
	case ActionCycleAudio:
		n.cycleChannelLocked("audio")
	case ActionToggleAudio:
		next := n.routing.Clone()
		next.Audio.Enabled = !next.Audio.Enabled
		next.PresetID = ""
		next.Revision++
		n.applyRoutingLocked(next, true)
	case ActionReclaimAll:
		n.resetMicrophoneLocked()
		return n.reclaimAllLocked()
	case ActionOpenPanel:
		if n.observer.OnPanel != nil {
			d := n.reclaimAllLocked()
			n.observer.OnPanel()
			return d
		}
	}
	return n.decisionLocked()
}

func (n *Node) reclaimAllLocked() desktop.Decision {
	next := n.routing.Clone()
	next.Pointer.Target = n.localName
	next.Keyboard.Target = n.localName
	next.PresetID = ""
	next.Revision++
	n.applyRoutingLocked(next, true)
	d := n.decisionLocked()
	d.Warp = true
	d.Point = n.restorePos
	return d
}

func gestureActionCode(name string) uint16 {
	switch name {
	case "mission_control":
		return protocol.GestureActionMissionControl
	case "show_desktop":
		return protocol.GestureActionShowDesktop
	case "app_expose":
		return protocol.GestureActionAppExpose
	case "switch_app":
		return protocol.GestureActionSwitchApp
	case "space_prev":
		return protocol.GestureActionSpacePrev
	case "space_next":
		return protocol.GestureActionSpaceNext
	default:
		return protocol.GestureActionNone
	}
}

func (n *Node) handleGestureLocked(e protocol.Event) desktop.Decision {
	cfg := n.routing.Gestures
	if !cfg.Enabled {
		return n.decisionLocked()
	}
	var actionName string
	switch e.Key {
	case protocol.GestureSwipeUp3, protocol.GestureSwipeUp4:
		actionName = cfg.SwipeUp3
	case protocol.GestureSwipeDown3, protocol.GestureSwipeDown4:
		actionName = cfg.SwipeDown3
	case protocol.GestureSwipeLeft3, protocol.GestureSwipeLeft4:
		actionName = cfg.SwipeLeft3
	case protocol.GestureSwipeRight3, protocol.GestureSwipeRight4:
		actionName = cfg.SwipeRight3
	}
	action := gestureActionCode(actionName)
	if action == protocol.GestureActionNone {
		return n.decisionLocked()
	}

	// Use the same screen as two-finger scrolling, regardless of which
	// mouse or trackpad last moved the cursor.
	target := n.effectivePointerTargetLocked()
	if target == n.localName {
		if cfg.HandleLocal && n.device != nil {
			dev := n.device
			go func() { _ = dev.Inject(protocol.Event{Kind: protocol.Gesture, Key: action}) }()
		}
		return n.decisionLocked()
	}
	if peer := n.peers[target]; peer != nil {
		peer.queue.pushInput(codePointer, encodeEventBody(protocol.Event{Kind: protocol.Gesture, Key: action}))
	}
	return n.decisionLocked()
}

func (n *Node) handlePointerLocked(e protocol.Event) desktop.Decision {
	src := n.routing.Pointer.Source
	if src == RouteOff || (src != "" && src != RouteAny && src != n.localName) {
		return n.decisionLocked()
	}

	target := n.effectivePointerTargetLocked()
	// Edge-crossing mode while local.
	if target == n.localName {
		if src == RouteAny && len(n.peers) > 0 {
			return n.localPointerLocked(e)
		}
		if n.routing.Pointer.Target == RouteEdge && e.Kind == protocol.Move && !e.Held {
			return n.crossEdgeLocked(n.localName, n.device.Bounds(), e.Point, true)
		}
		return n.decisionLocked()
	}

	peer := n.peers[target]
	if peer == nil {
		return n.reclaimAllLocked()
	}
	// A local absolute sample may race the focus notification before
	// the native hook has switched to relative capture.
	if e.Kind == protocol.Move {
		return n.decisionLocked()
	}

	if !peer.pointerDeltas && n.routing.Pointer.Target == RouteEdge {
		return n.sendLegacyPointerLocked(peer, e)
	}

	peer.queue.pushInput(codePointer, encodeEventBody(e))
	return n.decisionLocked()
}

func (p *remotePeer) sendKey(e protocol.Event) {
	p.queue.pushInput(codeKeyboard, encodeEventBody(e))
}

func (n *Node) releaseKeyboardLocked(target string) {
	if p := n.peers[target]; p != nil {
		p.sendKey(protocol.Event{Kind: protocol.Leave})
	}
	clear(n.pressedKeys)
	n.macKeys = desktop.MacShortcutState{}
}

func (n *Node) handleKeyboardLocked(e protocol.Event) desktop.Decision {
	target, capture := n.shouldCaptureKeyboardLocked()
	if !capture {
		return n.decisionLocked()
	}
	peer := n.peers[target]
	if peer == nil {
		return n.decisionLocked()
	}
	switch e.Kind {
	case protocol.KeyDown:
		n.pressedKeys[e.ID] = struct{}{}
	case protocol.KeyUp:
		delete(n.pressedKeys, e.ID)
	}
	if runtime.GOOS == "windows" && peer.info.OS == "darwin" && !peer.info.WinKeys && n.keymap.MacShortcuts.Enabled {
		n.macKeys.Map(e, n.keymap.MacShortcuts, peer.sendKey)
		if len(n.pressedKeys) > 1 {
			n.macKeys.CancelTap()
		}
	} else {
		peer.sendKey(e)
	}
	return n.decisionLocked()
}

func (n *Node) crossEdgeLocked(from string, rect protocol.Rect, point protocol.Point, local bool) desktop.Decision {
	if _, ok := n.layout.Screens[from]; !ok {
		return n.decisionLocked()
	}
	gap := 0
	if local {
		gap = 1
	}
	edges := [...]bool{
		point.X < rect.X+gap,
		point.X >= rect.X+rect.W-gap,
		point.Y < rect.Y+gap,
		point.Y >= rect.Y+rect.H-gap,
	}
	for i, hit := range edges {
		if !hit {
			continue
		}
		name, nextPos, ok := n.resolveEdgeNeighborLocked(from, i, rect, point)
		if !ok {
			continue
		}
		if name == n.localName {
			if prev := n.peers[n.pointerFocus]; prev != nil {
				prev.queue.pushInput(codePointer, encodeEventBody(protocol.Event{Kind: protocol.Leave}))
			}
			n.pointerFocus = n.localName
			d := n.decisionLocked()
			d.Warp = true
			d.Point = nextPos
			n.broadcastFocusLocked()
			n.notifyFocusLocked()
			return d
		}
		p := n.peers[name]
		if p == nil {
			continue
		}
		if from == n.localName {
			inset := protocol.Rect{
				X: rect.X + min(4, (rect.W-1)/2),
				Y: rect.Y + min(4, (rect.H-1)/2),
				W: max(rect.W-8, 1),
				H: max(rect.H-8, 1),
			}
			n.restorePos = inset.Clamp(point)
		} else if prev := n.peers[n.pointerFocus]; prev != nil && prev != p {
			prev.queue.pushInput(codePointer, encodeEventBody(protocol.Event{Kind: protocol.Leave}))
		}
		n.pointerFocus = p.info.Name
		n.cursor = sharedCursor{}
		if !p.pointerDeltas {
			n.pointerPos = nextPos
		}
		n.broadcastFocusLocked()
		p.queue.pushInput(codePointer, encodeEventBody(protocol.Event{Kind: protocol.Enter, Point: nextPos}))
		n.syncClipboardToLocked(p)
		n.notifyFocusLocked()
		return n.decisionLocked()
	}
	return n.decisionLocked()
}

func (n *Node) resolveEdgeNeighborLocked(from string, edge int, fromBounds protocol.Rect, point protocol.Point) (string, protocol.Point, bool) {
	if n.layout.HasCompleteRects() {
		fromCanvas, ok := n.layout.Rects[from]
		if !ok {
			return "", protocol.Point{}, false
		}
		clamped := fromBounds.Clamp(point)
		for cand, candCanvas := range n.layout.Rects {
			if cand == from || fromCanvas.TouchingSide(candCanvas) != edge {
				continue
			}
			var toBounds protocol.Rect
			if cand == n.localName {
				toBounds = n.device.Bounds()
			} else if p := n.peers[cand]; p != nil {
				toBounds = p.rect
			} else {
				continue
			}
			if edge == 0 || edge == 1 {
				relY := float64(clamped.Y-fromBounds.Y) / float64(max(1, fromBounds.H-1))
				canvasY := float64(fromCanvas.Y) + relY*float64(fromCanvas.H)
				segMin := float64(max(fromCanvas.Y, candCanvas.Y))
				segMax := float64(min(fromCanvas.Y+fromCanvas.H, candCanvas.Y+candCanvas.H))
				if canvasY < segMin || canvasY > segMax {
					continue
				}
				toRelY := (canvasY - float64(candCanvas.Y)) / float64(max(1, candCanvas.H))
				if toRelY < 0 {
					toRelY = 0
				} else if toRelY > 1 {
					toRelY = 1
				}
				ty := toBounds.Y + int(math.Round(toRelY*float64(max(0, toBounds.H-1))))
				tx := toBounds.X + min(1, toBounds.W-1)
				if edge == 0 {
					tx = toBounds.X + max(toBounds.W-2, 0)
				}
				return cand, protocol.Point{X: tx, Y: ty}, true
			}
			relX := float64(clamped.X-fromBounds.X) / float64(max(1, fromBounds.W-1))
			canvasX := float64(fromCanvas.X) + relX*float64(fromCanvas.W)
			segMin := float64(max(fromCanvas.X, candCanvas.X))
			segMax := float64(min(fromCanvas.X+fromCanvas.W, candCanvas.X+candCanvas.W))
			if canvasX < segMin || canvasX > segMax {
				continue
			}
			toRelX := (canvasX - float64(candCanvas.X)) / float64(max(1, candCanvas.W))
			if toRelX < 0 {
				toRelX = 0
			} else if toRelX > 1 {
				toRelX = 1
			}
			tx := toBounds.X + int(math.Round(toRelX*float64(max(0, toBounds.W-1))))
			ty := toBounds.Y + min(1, toBounds.H-1)
			if edge == 2 {
				ty = toBounds.Y + max(toBounds.H-2, 0)
			}
			return cand, protocol.Point{X: tx, Y: ty}, true
		}
		return "", protocol.Point{}, false
	}

	cell, ok := n.layout.Screens[from]
	if !ok {
		return "", protocol.Point{}, false
	}
	step := edgeSteps[edge]
	name := n.cells[share.Cell{Column: cell.Column + step.Column, Row: cell.Row + step.Row}]
	if name == "" {
		return "", protocol.Point{}, false
	}
	var toBounds protocol.Rect
	if name == n.localName {
		toBounds = n.device.Bounds()
	} else if p := n.peers[name]; p != nil {
		toBounds = p.rect
	} else {
		return "", protocol.Point{}, false
	}
	return name, edgePoint(edge, fromBounds, toBounds, point), true
}

func (n *Node) broadcastFocusLocked() {
	if n.pointerFocus == "" {
		return
	}
	msg := []byte(n.pointerFocus)
	for _, p := range n.peers {
		p.queue.pushCtrl(codeFocus, msg)
	}
}

func (n *Node) notifyFocusLocked() {
	n.reconcileMicrophoneLocked()
	if n.observer.OnRouting != nil {
		n.observer.OnRouting(n.routing.Clone(), n.effectivePointerTargetLocked(), n.effectiveKeyboardTargetLocked())
	}
}

func (n *Node) RequestWinKeys(name string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	p := n.peers[name]
	if p == nil || !p.info.WinKeys || p.info.OS != "darwin" || p.fingerprint == "" || !p.queue.pushCtrl(codeWinKeys, nil) {
		return errors.New("请连接已内置 WinKeys 的 Mac 版 Seam")
	}
	return nil
}

func (n *Node) syncClipboardToLocked(p *remotePeer) {
	if !n.clipboard {
		return
	}
	if p.clip != nil {
		select {
		case p.clip.edge <- struct{}{}:
		default:
		}
		return
	}
	go func() {
		if text, err := n.device.ReadClipboard(); err == nil && protocol.ValidText(text) {
			n.mu.Lock()
			if n.clipboard {
				p.queue.pushCtrl(codeClipboard, []byte(text))
			}
			n.mu.Unlock()
		}
	}()
}

func (n *Node) reconcileAudioLocked() {
	if n.audioCtx == nil || n.audioCtx.Err() != nil {
		return
	}
	ar := n.routing.Audio
	isAudioSource := len(ar.Sources) == 0 || slices.Contains(ar.Sources, n.localName)
	wantCapture := ar.Enabled && ar.Target != "" && ar.Target != n.localName &&
		isAudioSource && n.peers[ar.Target] != nil
	wantRender := ar.Enabled && ar.Target == n.localName && len(n.peers) > 0

	// Tap 的静音策略在创建时固定。等旧采集退出再重建，避免同时挂载两个 Tap。
	if n.captureActive && (!wantCapture || n.captureMuted != ar.MuteSource) {
		n.captureCancel()
	}
	if wantCapture && !n.captureActive {
		n.captureMuted = ar.MuteSource
		cctx, cancel := context.WithCancel(n.audioCtx)
		n.captureCancel = cancel
		n.captureActive = true
		targetName := ar.Target
		muteLocal := ar.MuteSource
		go func() {
			err := n.audioEngine.Capture(cctx, muteLocal, func(pcm []byte) {
				seq := n.audioSeq.Add(1)
				n.mu.Lock()
				t := n.routing.Audio.Target
				p := n.peers[t]
				n.mu.Unlock()
				if p != nil && cctx.Err() == nil {
					p.queue.pushAudio(audio.Packet{
						Seq:        seq,
						SampleRate: audio.SampleRate,
						Channels:   audio.Channels,
						PCM:        pcm,
					})
				}
			})
			if err != nil && cctx.Err() == nil {
				n.logger.Printf("audio capture -> %s: %v", targetName, err)
			}
			n.mu.Lock()
			n.captureActive = false
			n.captureCancel = nil
			if cctx.Err() != nil {
				n.reconcileAudioLocked()
			}
			n.mu.Unlock()
		}()
	}

	n.syncMacStream(wantRender, ar)
	if wantRender && !n.renderActive {
		rctx, cancel := context.WithCancel(n.audioCtx)
		n.renderCancel = cancel
		n.renderActive = true
		go func() {
			err := n.audioEngine.Render(rctx, n.mixer)
			if err != nil && rctx.Err() == nil {
				n.logger.Printf("audio render: %v", err)
			}
			n.mu.Lock()
			if rctx.Err() == nil {
				n.renderActive = false
				n.syncMacStream(false, AudioRoute{})
			}
			n.mu.Unlock()
		}()
	} else if !wantRender && n.renderActive {
		n.renderCancel()
		n.renderCancel = nil
		n.renderActive = false
		n.mixer.Clear()
	}
}

func (n *Node) stopAudio() {
	n.mu.Lock()
	run := n.mic.run
	n.resetMicrophoneLocked()
	n.syncMacStream(false, AudioRoute{})
	if n.captureCancel != nil {
		n.captureCancel()
		n.captureCancel = nil
		n.captureActive = false
	}
	if n.renderCancel != nil {
		n.renderCancel()
		n.renderCancel = nil
		n.renderActive = false
	}
	n.mu.Unlock()
	// The virtual receiver restores Windows' original default input before
	// returning. Let it finish before the desktop process exits.
	if run != nil && run.mixer != nil {
		<-run.done
	}
	n.mixer.Clear()
}

func edgePoint(edge int, from, to protocol.Rect, point protocol.Point) protocol.Point {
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
