// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"seam/internal/audio"
	"seam/internal/desktop"
	"seam/internal/discovery"
	"seam/internal/matrix"
	"seam/internal/share"
	"seam/internal/transport"
	"seam/internal/updater"
	"seam/internal/vbcable"

	"github.com/egoist/mygo"
)

type DeviceStatus struct {
	Microphone   string  `json:"microphone"`
	MicOutput    string  `json:"micOutput"`
	MicEnabled   bool    `json:"micEnabled"`
	WinKeys      bool    `json:"winKeys"`
	OS           string  `json:"os"`
	RTTMillis    float64 `json:"rttMs"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	AudioCapture bool    `json:"audioCapture"`
	AudioRender  bool    `json:"audioRender"`
	Protocol     uint16  `json:"protocol"`
}

type DiscoveredDevice struct {
	Name        string `json:"name"`
	OS          string `json:"os"`
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint"`
	Code        string `json:"code"`
	Trusted     bool   `json:"trusted"`
	Connected   bool   `json:"connected"`
	Connecting  bool   `json:"connecting"`
}

type PendingPair struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	OS          string `json:"os"`
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint"`
	Code        string `json:"code"`
}

type OutgoingPair struct {
	Name        string `json:"name"`
	OS          string `json:"os"`
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint"`
	Code        string `json:"code"`
	Waiting     bool   `json:"waiting"`
}

type Record struct {
	Time  string `json:"time"`
	Text  string `json:"text"`
	Level string `json:"level"`
}

type Status struct {
	Phase          string                  `json:"phase"`
	Focus          string                  `json:"focus"`
	ActivePointer  string                  `json:"activePointer"`
	KeyboardFocus  string                  `json:"keyboardFocus"`
	Error          string                  `json:"error"`
	Address        string                  `json:"address"`
	ListenPort     int                     `json:"listenPort"`
	Protocol       uint16                  `json:"protocol"`
	LocalName      string                  `json:"localName"`
	LocalOS        string                  `json:"localOs"`
	Local          DeviceStatus            `json:"local"`
	Peers          map[string]DeviceStatus `json:"peers"`
	Discovered     []DiscoveredDevice      `json:"discovered"`
	Pending        []PendingPair           `json:"pending"`
	Outgoing       *OutgoingPair           `json:"outgoing"`
	Recovery       *LinkRecovery           `json:"recovery"`
	Routing        matrix.RoutingState     `json:"routing"`
	Layout         share.Layout            `json:"layout"`
	ActiveLayoutID string                  `json:"activeLayoutId"`
	Audio          matrix.AudioMetrics     `json:"audio"`
	Microphone     matrix.MicrophoneStatus `json:"microphone"`
	Leader         matrix.LeaderState      `json:"leader"`
	Update         updater.State           `json:"update"`
	Records        []Record                `json:"records"`
}

type Workspace struct {
	Config      Config   `json:"config"`
	Fingerprint string   `json:"fingerprint"`
	Addresses   []string `json:"addresses"`
	Status      Status   `json:"status"`
}

type pendingEntry struct {
	info     PendingPair
	decision chan bool
}

type Controller struct {
	winKeys             func(int32)
	lastWinKeys         time.Time
	mu                  sync.Mutex
	dir, cert, key, pin string
	ips                 []string
	config              Config
	status              Status
	node                *matrix.Node
	disc                *discovery.Service
	discovered          []discovery.Peer
	pending             map[string]*pendingEntry
	outgoing            *OutgoingPair
	outgoingCancel      context.CancelFunc
	outgoingCtx         context.Context
	recoveredAt         time.Time
	reqSeq              atomic.Uint64
	openPanel           func()
	upd                 *updater.Manager
	updCancel           context.CancelFunc

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgDone   chan struct{}
}

func Open(dir string) (*Controller, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, err
	}
	cert, key, pin, err := identity(dir, cfg.localName())
	if err != nil {
		return nil, err
	}
	caps := audio.Probe()
	local := cfg.localName()
	c := &Controller{
		winKeys: loadWinKeys(),
		dir:     dir, cert: cert, key: key, pin: pin, ips: addresses(), config: cfg,
		pending: make(map[string]*pendingEntry),
		status: Status{
			Phase:          "listening",
			Focus:          local,
			KeyboardFocus:  local,
			LocalName:      local,
			LocalOS:        runtime.GOOS,
			Local:          DeviceStatus{OS: runtime.GOOS, AudioCapture: caps.Capture, AudioRender: caps.Render},
			Peers:          make(map[string]DeviceStatus),
			Discovered:     []DiscoveredDevice{},
			Pending:        []PendingPair{},
			Routing:        cfg.Routing.Clone(),
			Layout:         matrix.CloneLayout(cfg.Layout),
			ActiveLayoutID: cfg.ActiveLayoutID,
			Audio:          matrix.AudioMetrics{Note: caps.Note},
			Records:        []Record{},
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.bgCancel, c.bgDone = cancel, make(chan struct{})
	c.status.Local.WinKeys = c.winKeys != nil
	go c.runBackground(ctx, desktop.Open, time.Second)
	return c, nil
}

// One lifetime for the app, one shorter lifetime for each authorized session.
// Don't advertise an unusable device or leave a peer capturing input while
// macOS is waiting for the user to grant (or re-grant) Accessibility.
func (c *Controller) runBackground(parent context.Context, open func(bool) (desktop.Desktop, error), retry time.Duration) {
	defer close(c.bgDone)
	for parent.Err() == nil {
		c.mu.Lock()
		clipboard := c.config.Clipboard
		c.mu.Unlock()
		device, err := open(clipboard)
		if err == nil {
			err = c.serveDesktop(parent, device)
			device.Close()
		}
		if parent.Err() != nil {
			return
		}
		waiting := errors.Is(err, desktop.ErrAccessibility)
		c.mu.Lock()
		if waiting {
			if c.status.Phase != "permission" {
				c.status.Phase = "permission"
				c.status.Error = desktop.ErrAccessibility.Error()
				c.record("error", c.status.Error)
			}
		} else {
			c.status.Phase = "idle"
			if err != nil {
				c.status.Error = err.Error()
				c.record("error", err.Error())
			}
		}
		c.mu.Unlock()
		if !waiting {
			return
		}
		select {
		case <-parent.Done():
			return
		case <-time.After(retry):
		}
	}
}

func (c *Controller) serveDesktop(parent context.Context, device desktop.Desktop) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	c.mu.Lock()
	cfg := c.config.clone()
	localName := cfg.localName()
	caps := audio.Probe()

	srvTLS, err := transport.PairingServerConfig(c.cert, c.key)
	if err != nil {
		c.mu.Unlock()
		return err
	}
	rawListener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		// Fall back to any free port so multiple instances or occupied ports still work seamlessly!
		rawListener, err = net.Listen("tcp", ":0")
	}
	if err != nil {
		c.mu.Unlock()
		return fmt.Errorf("无法监听端口: %w", err)
	}
	tcpAddr := rawListener.Addr().(*net.TCPAddr)
	listenPort := tcpAddr.Port
	tlsListener := tls.NewListener(rawListener, srvTLS)
	defer tlsListener.Close()

	disc := discovery.New(localName, runtime.GOOS, c.pin, listenPort, func(peers []discovery.Peer) {
		c.mu.Lock()
		c.discovered = peers
		c.mu.Unlock()
	})
	c.disc = disc
	c.bgCtx = ctx
	c.status.ListenPort = listenPort
	c.status.Address = rawListener.Addr().String()
	if c.status.Phase == "permission" {
		c.record("success", "辅助功能已授权，互联服务已恢复")
	}
	c.status.Phase = "listening"
	c.status.Error = ""

	bounds := device.Bounds()
	c.status.Local = DeviceStatus{
		WinKeys: c.winKeys != nil,
		OS:      runtime.GOOS, Width: bounds.W, Height: bounds.H,
		AudioCapture: caps.Capture, AudioRender: caps.Render, Protocol: matrix.ProtocolVersion,
	}
	if c.syncDeviceResolutionLocked(localName, bounds.W, bounds.H) {
		_ = saveConfig(c.dir, c.config)
		cfg = c.config.clone()
	}
	logger := log.New(logSink{c}, "", 0)
	node := matrix.NewNode(matrix.Options{
		LocalName:      localName,
		Layout:         cfg.Layout,
		LayoutPresets:  cfg.LayoutPresets,
		ActiveLayoutID: cfg.ActiveLayoutID,
		Routing:        cfg.Routing,
		Presets:        cfg.Presets,
		Keymap:         cfg.Keymap,
		PanelShortcut:  cfg.PanelShortcut,
		Device:         device,
		Clipboard:      cfg.Clipboard,
		Logger:         logger,
		Authorizer:     c.authorizeIncoming,
		Observer: matrix.Observer{
			OnWinKeys: c.winKeysHandler(),
			OnPeer:    c.onPeer,
			OnRouting: c.onRouting,
			OnLayout:  c.onLayout,
			OnPanel:   func() { c.triggerOpenPanel() },
		},
	})
	c.node = node
	c.record("info", fmt.Sprintf("局域网自动发现已就绪 · 端口 %d", listenPort))
	c.mu.Unlock()

	discDone := make(chan struct{})
	go func() {
		defer close(discDone)
		_ = disc.Run(ctx)
	}()

	err = node.Serve(ctx, tlsListener)
	cancel()
	c.mu.Lock()
	c.node, c.disc, c.bgCtx = nil, nil, nil
	c.status.ListenPort, c.status.Address = 0, ""
	c.status.Focus, c.status.KeyboardFocus = localName, localName
	c.status.Recovery = nil
	c.mu.Unlock()
	<-discDone
	c.mu.Lock()
	c.discovered = nil
	c.mu.Unlock()
	return err
}

func (c *Controller) triggerOpenPanel() {
	c.mu.Lock()
	fn := c.openPanel
	c.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (c *Controller) authorizeIncoming(ctx context.Context, req matrix.PairRequest, onWait func()) bool {
	c.mu.Lock()
	if c.config.isTrustedFingerprint(req.Fingerprint) {
		var (
			needUpdate     bool
			updatedLayout  share.Layout
			updatedPresets []matrix.LayoutPreset
			updatedRouting []matrix.Preset
			node           = c.node
		)
		if c.config.ensureScreenInLayout(req.Name) {
			c.status.Layout = matrix.CloneLayout(c.config.Layout)
			c.status.ActiveLayoutID = c.config.ActiveLayoutID
			_ = saveConfig(c.dir, c.config)
			updatedLayout = matrix.CloneLayout(c.config.Layout)
			updatedPresets = cloneLayoutPresets(c.config.LayoutPresets)
			updatedRouting = clonePresets(c.config.Presets)
			needUpdate = true
		}
		c.mu.Unlock()
		if needUpdate && node != nil {
			node.SetPresets(updatedRouting)
			node.SetLayoutPresets(updatedPresets)
			node.UpdateLayout(updatedLayout)
		}
		return true
	}

	id := fmt.Sprintf("req-%d", c.reqSeq.Add(1))
	code := discovery.PairCode(c.pin, req.Fingerprint)
	entry := &pendingEntry{
		info: PendingPair{
			ID:          id,
			Name:        req.Name,
			OS:          req.OS,
			Address:     req.Address,
			Fingerprint: req.Fingerprint,
			Code:        code,
		},
		decision: make(chan bool, 1),
	}
	c.pending[id] = entry
	c.record("info", fmt.Sprintf("收到来自 %s (%s) 的互联请求 · 验证码 %s", req.Name, req.OS, code))
	c.mu.Unlock()

	onWait()
	c.triggerOpenPanel()

	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	select {
	case ok := <-entry.decision:
		if ok {
			c.mu.Lock()
			c.config.trustPeer(req.Fingerprint, req.Name)
			var (
				needUpdate     bool
				updatedLayout  share.Layout
				updatedPresets []matrix.LayoutPreset
				updatedRouting []matrix.Preset
				node           = c.node
			)
			if c.config.ensureScreenInLayout(req.Name) {
				c.status.Layout = matrix.CloneLayout(c.config.Layout)
				c.status.ActiveLayoutID = c.config.ActiveLayoutID
				updatedLayout = matrix.CloneLayout(c.config.Layout)
				updatedPresets = cloneLayoutPresets(c.config.LayoutPresets)
				updatedRouting = clonePresets(c.config.Presets)
				needUpdate = true
			}
			_ = saveConfig(c.dir, c.config)
			c.record("success", fmt.Sprintf("已接受 %s 并建立加密互联", req.Name))
			c.mu.Unlock()
			if needUpdate && node != nil {
				node.SetPresets(updatedRouting)
				node.SetLayoutPresets(updatedPresets)
				node.UpdateLayout(updatedLayout)
			}
		} else {
			c.mu.Lock()
			c.record("info", fmt.Sprintf("已拒绝 %s 的连接请求", req.Name))
			c.mu.Unlock()
		}
		return ok
	case <-ctx.Done():
		return false
	}
}

func (c *Controller) Workspace() Workspace {
	status := c.Status()
	c.mu.Lock()
	defer c.mu.Unlock()
	return Workspace{c.config.clone(), c.pin, slices.Clone(c.ips), status}
}

func (c *Controller) Status() Status {
	// Focus notifications take the controller lock from inside the node.
	// Polling must never hold the controller lock while waiting on the node.
	c.mu.Lock()
	node := c.node
	c.mu.Unlock()
	var snap matrix.Snapshot
	if node != nil {
		snap = node.Snapshot()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	status := c.status
	if status.Recovery != nil && status.Recovery.State == "restored" && time.Since(c.recoveredAt) > 6*time.Second {
		status.Recovery = nil
	}
	connectedNames := make(map[string]bool)
	if node != nil && c.node == node {
		status.Focus = snap.PointerFocus
		status.ActivePointer = snap.ActivePointer
		status.KeyboardFocus = snap.KeyboardFocus
		status.Routing = snap.Routing
		status.Layout = snap.Layout
		status.ActiveLayoutID = snap.ActiveLayoutID
		status.Audio = snap.Audio
		status.Microphone = snap.Microphone
		status.Local.Microphone = snap.Microphone.Input
		status.Local.MicOutput = snap.Microphone.Output
		status.Local.MicEnabled = true
		status.Leader = snap.Leader
		peers := make(map[string]DeviceStatus, len(snap.Peers))
		for name, p := range snap.Peers {
			if p.Stalled {
				status.Recovery = &LinkRecovery{Name: name, State: "stalled"}
			}
			connectedNames[name] = true
			peers[name] = DeviceStatus{
				Microphone:   p.Microphone,
				MicOutput:    p.MicOutput,
				MicEnabled:   p.MicEnabled,
				WinKeys:      p.WinKeys,
				OS:           p.OS,
				RTTMillis:    p.RTTMillis,
				Width:        p.Width,
				Height:       p.Height,
				AudioCapture: p.AudioCapture,
				AudioRender:  p.AudioRender,
				Protocol:     matrix.ProtocolVersion,
			}
		}
		status.Peers = peers
		if len(peers) > 0 {
			status.Phase = "connected"
		} else if c.outgoing != nil {
			status.Phase = "connecting"
		} else {
			status.Phase = "listening"
		}
	} else {
		status.LocalName = c.config.localName()
		status.Routing = c.config.Routing.Clone()
		status.Layout = matrix.CloneLayout(c.config.Layout)
		status.ActiveLayoutID = c.config.ActiveLayoutID
		status.Peers = maps.Clone(c.status.Peers)
	}

	disc := make([]DiscoveredDevice, 0, len(c.discovered))
	for _, p := range c.discovered {
		connecting := c.outgoing != nil && (c.outgoing.Fingerprint == p.Fingerprint || c.outgoing.Address == p.Address)
		disc = append(disc, DiscoveredDevice{
			Name:        p.Name,
			OS:          p.OS,
			Address:     p.Address,
			Fingerprint: p.Fingerprint,
			Code:        discovery.PairCode(c.pin, p.Fingerprint),
			Trusted:     c.config.isTrustedFingerprint(p.Fingerprint),
			Connected:   connectedNames[p.Name],
			Connecting:  connecting,
		})
	}
	status.Discovered = disc

	pending := make([]PendingPair, 0, len(c.pending))
	for _, e := range c.pending {
		pending = append(pending, e.info)
	}
	slices.SortFunc(pending, func(a, b PendingPair) int { return strings.Compare(a.ID, b.ID) })
	status.Pending = pending

	if c.outgoing != nil {
		cp := *c.outgoing
		status.Outgoing = &cp
	} else {
		status.Outgoing = nil
	}
	status.Records = slices.Clone(status.Records)
	if c.upd != nil {
		status.Update = c.upd.State()
	}
	return status
}

func (c *Controller) CopyFingerprint() {
	mygo.Clipboard.WriteText(c.pin)
}

func SetPanelShortcut(c *Controller, open func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.openPanel = open
}

func (c *Controller) PanelShortcut() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.PanelShortcut == "" {
		return matrix.DefaultPanelShortcut()
	}
	return c.config.PanelShortcut
}

func (c *Controller) UpdatePanelShortcut(chord string) (string, error) {
	norm := matrix.NormalizeChord(chord)
	if norm == "" {
		return "", errors.New("无效的快捷键格式")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.PanelShortcut = norm
	if err := saveConfig(c.dir, c.config); err != nil {
		return norm, err
	}
	if c.node != nil {
		c.node.SetPanelShortcut(norm)
	}
	return norm, nil
}

// RefreshDiscovery sends an immediate LAN discovery probe.
func (c *Controller) RefreshDiscovery() {
	c.mu.Lock()
	d := c.disc
	c.mu.Unlock()
	if d != nil {
		d.Probe()
	}
}

// ConnectPeer initiates a 1-click encrypted connection to a discovered or manual LAN device.
func (c *Controller) ConnectPeer(address, fingerprint, name string) error {
	address = strings.TrimSpace(address)
	fingerprint = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(fingerprint), ":", ""))
	name = strings.TrimSpace(name)
	if _, _, err := net.SplitHostPort(address); err != nil {
		return errors.New("请输入有效的设备地址，例如 192.168.1.25:24800")
	}

	c.mu.Lock()
	node := c.node
	bgCtx := c.bgCtx
	if node == nil || bgCtx == nil {
		c.mu.Unlock()
		return errors.New("本地互联服务尚未就绪，请检查系统权限")
	}
	if c.outgoingCancel != nil {
		c.outgoingCancel()
	}
	dialCtx, dialCancel := context.WithCancel(bgCtx)
	c.outgoingCancel = dialCancel
	c.outgoingCtx = dialCtx
	c.status.Recovery = nil
	code := ""
	if fingerprint != "" {
		code = discovery.PairCode(c.pin, fingerprint)
	}
	c.outgoing = &OutgoingPair{
		Name:        name,
		Address:     address,
		Fingerprint: fingerprint,
		Code:        code,
		Waiting:     false,
	}
	c.status.Error = ""
	c.record("info", fmt.Sprintf("正在向 %s 发起互联…", firstNonEmpty(name, address)))
	c.mu.Unlock()

	cliTLS, err := transport.PairingClientConfig(c.cert, c.key, fingerprint)
	if err != nil {
		c.clearOutgoing(dialCtx, dialCancel)
		return err
	}

	go func() {
		defer c.clearOutgoing(dialCtx, dialCancel)
		err := node.DialPeer(dialCtx, address, cliTLS, matrix.DialCallbacks{
			ExpectApproval: true,
			OnWait: func(remoteName, remoteOS, remoteFP string) {
				c.mu.Lock()
				if c.outgoingCtx == dialCtx && c.outgoing != nil {
					c.outgoing.Name = remoteName
					c.outgoing.OS = remoteOS
					c.outgoing.Fingerprint = remoteFP
					c.outgoing.Code = discovery.PairCode(c.pin, remoteFP)
					c.outgoing.Waiting = true
				}
				c.record("info", fmt.Sprintf("等待 %s 点击接受… 验证码 %s", remoteName, discovery.PairCode(c.pin, remoteFP)))
				c.mu.Unlock()
			},
			OnAccepted: func(remoteName, remoteOS, remoteFP string) {
				c.mu.Lock()
				if c.outgoingCtx != dialCtx || dialCtx.Err() != nil {
					c.mu.Unlock()
					return
				}
				name, fingerprint = remoteName, remoteFP
				c.config.trustPeer(remoteFP, remoteName)
				var (
					needUpdate     bool
					updatedLayout  share.Layout
					updatedPresets []matrix.LayoutPreset
					updatedRouting []matrix.Preset
					node           = c.node
				)
				if c.config.ensureScreenInLayout(remoteName) {
					c.status.Layout = matrix.CloneLayout(c.config.Layout)
					c.status.ActiveLayoutID = c.config.ActiveLayoutID
					updatedLayout = matrix.CloneLayout(c.config.Layout)
					updatedPresets = cloneLayoutPresets(c.config.LayoutPresets)
					updatedRouting = clonePresets(c.config.Presets)
					needUpdate = true
				}
				_ = saveConfig(c.dir, c.config)
				c.outgoing = nil
				c.record("success", fmt.Sprintf("%s (%s) 已接受并建立互联", remoteName, remoteOS))
				c.mu.Unlock()
				if needUpdate && node != nil {
					node.SetPresets(updatedRouting)
					node.SetLayoutPresets(updatedPresets)
					node.UpdateLayout(updatedLayout)
				}
			},
		})
		for errors.Is(err, matrix.ErrLinkTimeout) && dialCtx.Err() == nil {
			err = c.retryLink(dialCtx, node, name, address, fingerprint)
		}
		if err != nil && dialCtx.Err() == nil && bgCtx.Err() == nil {
			c.mu.Lock()
			c.status.Error = err.Error()
			c.record("error", fmt.Sprintf("连接 %s 失败: %v", firstNonEmpty(name, address), err))
			c.mu.Unlock()
		}
	}()
	return nil
}

func (c *Controller) clearOutgoing(ctx context.Context, cancel context.CancelFunc) {
	c.mu.Lock()
	if c.outgoingCtx == ctx {
		c.outgoing = nil
		c.outgoingCtx = nil
		c.outgoingCancel = nil
	}
	c.mu.Unlock()
	cancel()
}

// CancelConnect cancels an in-progress outgoing connection or approval wait.
func (c *Controller) CancelConnect() {
	c.mu.Lock()
	cancel := c.outgoingCancel
	c.outgoing = nil
	c.outgoingCancel = nil
	c.outgoingCtx = nil
	if r := c.status.Recovery; r != nil && r.State == "retrying" {
		c.status.Recovery = nil
		c.record("info", "已取消重连 "+r.Name)
	}
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// AcceptPair approves an incoming pairing request from another LAN device.
func (c *Controller) AcceptPair(id string) error {
	c.mu.Lock()
	entry := c.pending[id]
	c.mu.Unlock()
	if entry == nil {
		return errors.New("该连接请求已过期")
	}
	select {
	case entry.decision <- true:
	default:
	}
	return nil
}

// RejectPair declines an incoming pairing request.
func (c *Controller) RejectPair(id string) error {
	c.mu.Lock()
	entry := c.pending[id]
	c.mu.Unlock()
	if entry == nil {
		return nil
	}
	select {
	case entry.decision <- false:
	default:
	}
	return nil
}

// DisconnectPeer closes a single connected peer session without stopping LAN discovery.
func (c *Controller) DisconnectPeer(name string) {
	c.DismissRecovery(name)
	c.mu.Lock()
	node := c.node
	c.mu.Unlock()
	if node != nil {
		node.DisconnectPeer(name)
	}
}

// DisconnectAll disconnects every active peer while keeping LAN discovery ready.
func (c *Controller) DisconnectAll() {
	c.CancelConnect()
	c.mu.Lock()
	node := c.node
	c.status.Recovery = nil
	c.mu.Unlock()
	if node != nil {
		node.DisconnectAll()
	}
}

// ForgetTrusted removes a previously paired device from the trusted list.
func (c *Controller) ForgetTrusted(fingerprint string) error {
	fp := strings.ToLower(strings.TrimSpace(fingerprint))
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.config.TrustedPeers != nil {
		if r := c.status.Recovery; r != nil && r.State == "retrying" && c.config.TrustedPeers[fp] == r.Name {
			if c.outgoingCancel != nil {
				c.outgoingCancel()
			}
			c.status.Recovery = nil
		}
		delete(c.config.TrustedPeers, fp)
	}
	return saveConfig(c.dir, c.config)
}

func (c *Controller) Save(cfg Config) error {
	c.mu.Lock()
	if err := cfg.clean(); err != nil {
		c.mu.Unlock()
		return err
	}
	if err := saveConfig(c.dir, cfg); err != nil {
		c.mu.Unlock()
		return err
	}
	c.config = cfg.clone()
	c.status.LocalName = c.config.localName()
	c.status.Routing = c.config.Routing.Clone()
	c.status.Layout = matrix.CloneLayout(c.config.Layout)
	c.status.ActiveLayoutID = c.config.ActiveLayoutID
	layoutSnap := matrix.CloneLayout(c.config.Layout)
	activeLayoutID := c.config.ActiveLayoutID
	clipboard := c.config.Clipboard
	localName := c.config.localName()
	listenPort := c.status.ListenPort
	node := c.node
	disc := c.disc
	c.mu.Unlock()

	if node != nil {
		node.UpdateLayoutWithID(layoutSnap, activeLayoutID)
		node.SetClipboard(clipboard)
	}
	if disc != nil {
		disc.SetSelf(localName, listenPort)
	}
	return nil
}

// SaveLayoutPresets persists saved relative screen arrangements and updates the live node.
func (c *Controller) SaveLayoutPresets(presets []matrix.LayoutPreset) error {
	c.mu.Lock()
	for _, lp := range presets {
		if err := lp.Layout.Validate(); err != nil {
			c.mu.Unlock()
			return err
		}
	}
	c.config.LayoutPresets = cloneLayoutPresets(presets)
	if err := saveConfig(c.dir, c.config); err != nil {
		c.mu.Unlock()
		return err
	}
	snap := cloneLayoutPresets(c.config.LayoutPresets)
	node := c.node
	c.mu.Unlock()
	if node != nil {
		node.SetLayoutPresets(snap)
	}
	return nil
}

// ApplyLayoutPreset switches relative screen positions live and syncs across connected peers.
func (c *Controller) ApplyLayoutPreset(id string) (share.Layout, error) {
	c.mu.Lock()
	var found *matrix.LayoutPreset
	for i := range c.config.LayoutPresets {
		if c.config.LayoutPresets[i].ID == id {
			lp := c.config.LayoutPresets[i].Clone()
			found = &lp
			break
		}
	}
	if found == nil {
		cur := matrix.CloneLayout(c.config.Layout)
		c.mu.Unlock()
		return cur, fmt.Errorf("未找到位置方案 %q", id)
	}
	node := c.node
	c.config.Layout = matrix.CloneLayout(found.Layout)
	c.config.ActiveLayoutID = found.ID
	c.status.Layout = matrix.CloneLayout(found.Layout)
	c.status.ActiveLayoutID = found.ID
	_ = saveConfig(c.dir, c.config)
	c.record("info", "已切换屏幕位置 · "+found.Name)
	c.mu.Unlock()

	if node != nil {
		node.UpdateLayoutWithID(found.Layout, found.ID)
	}
	return matrix.CloneLayout(found.Layout), nil
}

// InstallCable opens the local virtual audio driver installer.
func (c *Controller) InstallCable(lang string) error {
	return vbcable.Run(lang)
}

// SetMicrophone selects a live source for this connection. Empty stops sharing.
func (c *Controller) SetMicrophone(source string) error {
	c.mu.Lock()
	node := c.node
	c.mu.Unlock()
	if node == nil {
		return errors.New("设备尚未连接")
	}
	return node.SetMicrophone(source)
}

func (c *Controller) RespondMicrophone(peer string, allow bool) error {
	c.mu.Lock()
	node := c.node
	c.mu.Unlock()
	if node == nil {
		return errors.New("未连接")
	}
	return node.RespondMicrophone(peer, allow)
}

// SetRouting switches pointer, keyboard, or audio routing live (even while connected).
func (c *Controller) SetRouting(next matrix.RoutingState) (matrix.RoutingState, error) {
	c.mu.Lock()
	if next.Audio.Sources == nil {
		next.Audio.Sources = []string{}
	}
	node := c.node
	if node == nil {
		next.Revision = c.config.Routing.Revision + 1
		c.config.Routing = next.Clone()
		c.status.Routing = next.Clone()
		_ = saveConfig(c.dir, c.config)
		c.mu.Unlock()
		return next, nil
	}
	c.mu.Unlock()

	applied := node.SetRouting(next)
	c.mu.Lock()
	c.config.Routing = applied.Clone()
	c.status.Routing = applied.Clone()
	_ = saveConfig(c.dir, c.config)
	c.mu.Unlock()
	return applied, nil
}

// ApplyPreset activates a routing preset instantaneously (live or offline).
func (c *Controller) ApplyPreset(id string) (matrix.RoutingState, error) {
	c.mu.Lock()
	var preset *matrix.Preset
	for i := range c.config.Presets {
		if c.config.Presets[i].ID == id {
			p := c.config.Presets[i].Clone()
			preset = &p
			break
		}
	}
	if preset == nil {
		cur := c.config.Routing.Clone()
		c.mu.Unlock()
		return cur, fmt.Errorf("未找到预设 %q", id)
	}
	node := c.node
	if node == nil {
		next := matrix.RoutingState{
			Pointer: preset.Pointer, Keyboard: preset.Keyboard, Audio: preset.Audio,
			Gestures: c.config.Routing.Gestures,
			PresetID: preset.ID, Revision: c.config.Routing.Revision + 1,
		}
		c.config.Routing = next.Clone()
		c.status.Routing = next.Clone()
		_ = saveConfig(c.dir, c.config)
		c.record("info", "已切换配置 · "+preset.Name)
		c.mu.Unlock()
		return next, nil
	}
	c.mu.Unlock()

	applied, ok := node.ApplyPreset(id)
	if !ok {
		return applied, fmt.Errorf("应用配置 %q 失败", id)
	}
	c.mu.Lock()
	c.config.Routing = applied.Clone()
	c.status.Routing = applied.Clone()
	_ = saveConfig(c.dir, c.config)
	c.record("info", "已切换配置 · "+preset.Name)
	c.mu.Unlock()
	return applied, nil
}

// CycleChannel cycles pointer, keyboard, or audio target live.
func (c *Controller) CycleChannel(channel string) (matrix.RoutingState, error) {
	c.mu.Lock()
	node := c.node
	if node == nil {
		c.mu.Unlock()
		return c.config.Routing.Clone(), nil
	}
	c.mu.Unlock()

	applied := node.CycleChannel(channel)
	c.mu.Lock()
	c.config.Routing = applied.Clone()
	c.status.Routing = applied.Clone()
	_ = saveConfig(c.dir, c.config)
	c.mu.Unlock()
	return applied, nil
}

// SavePresets persists custom presets and updates the active node immediately.
func (c *Controller) SavePresets(presets []matrix.Preset) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(presets) == 0 {
		return errors.New("至少保留一个配置方案")
	}
	c.config.Presets = clonePresets(presets)
	if err := saveConfig(c.dir, c.config); err != nil {
		return err
	}
	if c.node != nil {
		c.node.SetPresets(c.config.Presets)
	}
	return nil
}

// SaveKeymap persists the keyboard preferences and applies them live.
func (c *Controller) SaveKeymap(km matrix.Keymap) (matrix.Keymap, error) {
	clean := km.Clone()
	clean.Clean()
	c.mu.Lock()
	next := c.config
	next.Keymap = clean
	if err := saveConfig(c.dir, next); err != nil {
		c.mu.Unlock()
		return clean, err
	}
	c.config = next
	node := c.node
	c.mu.Unlock()
	// Waking the capture backend may call back into the controller.
	if node != nil {
		node.SetKeymap(clean)
	}
	return clean, nil
}

// ResetKeymap restores the streamlined default pointer/audio Leader bindings.
func (c *Controller) ResetKeymap() (matrix.Keymap, error) {
	c.mu.Lock()
	local := c.config.localName()
	remote := matrix.FirstRemote(c.config.Layout, local)
	km := matrix.DefaultKeymap(local, remote)
	km.MacShortcuts = c.config.Keymap.MacShortcuts
	c.mu.Unlock()
	return c.SaveKeymap(km)
}

// RunBinding executes any configured command binding by ID (works live or offline).
func (c *Controller) RunBinding(id string) (matrix.RoutingState, error) {
	c.mu.Lock()
	var found *matrix.KeyBinding
	for i := range c.config.Keymap.Bindings {
		if c.config.Keymap.Bindings[i].ID == id {
			b := c.config.Keymap.Bindings[i]
			found = &b
			break
		}
	}
	if found == nil {
		cur := c.config.Routing.Clone()
		c.mu.Unlock()
		return cur, fmt.Errorf("未找到指令 %q", id)
	}
	node := c.node
	if node != nil {
		c.mu.Unlock()
		applied := node.ExecuteBinding(*found)
		c.mu.Lock()
		c.config.Routing = applied.Clone()
		c.status.Routing = applied.Clone()
		_ = saveConfig(c.dir, c.config)
		if found.Label != "" {
			c.record("info", "执行指令 · "+found.Label)
		}
		c.mu.Unlock()
		return applied, nil
	}
	cur := c.config.Routing.Clone()
	c.mu.Unlock()
	return cur, nil
}

// Stop disconnects all peers and stops background services (called on app quit or tray Stop).
func (c *Controller) Stop() {
	c.DisconnectAll()
}

// AttachUpdater wires the GitHub tag updater into the controller and begins
// periodic silent release checks in the background.
func AttachUpdater(c *Controller, upd *updater.Manager) {
	if c == nil || upd == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	if c.updCancel != nil {
		c.updCancel()
	}
	c.upd = upd
	c.updCancel = cancel
	c.mu.Unlock()
	go upd.RunBackground(ctx)
}

// UpdateState returns the current release-tag update status.
func (c *Controller) UpdateState() updater.State {
	c.mu.Lock()
	upd := c.upd
	c.mu.Unlock()
	if upd == nil {
		return updater.State{Phase: "idle"}
	}
	return upd.State()
}

// CheckForUpdates queries GitHub releases and tags to detect newer versions.
func (c *Controller) CheckForUpdates() (updater.State, error) {
	c.mu.Lock()
	upd := c.upd
	c.mu.Unlock()
	if upd == nil {
		return updater.State{Phase: "error", Error: "updater_unavailable"}, errors.New("更新服务不可用")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := upd.Check(ctx)
	if err == nil && st.Latest != nil {
		c.mu.Lock()
		if st.Latest.IsNewer {
			c.record("info", fmt.Sprintf("发现新版本 %s（当前 %s）", st.Latest.Tag, st.CurrentTag))
		} else {
			c.record("info", fmt.Sprintf("当前已是最新版本 %s", st.CurrentTag))
		}
		c.mu.Unlock()
	}
	return st, err
}

// InstallUpdateTag pulls and verifies the release archive for tag (or latest if empty).
func (c *Controller) InstallUpdateTag(tag string) (updater.State, error) {
	c.mu.Lock()
	upd := c.upd
	c.mu.Unlock()
	if upd == nil {
		return updater.State{Phase: "error", Error: "updater_unavailable"}, errors.New("更新服务不可用")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	st, err := upd.InstallTag(ctx, tag)
	if err == nil && st.Selected != nil {
		c.mu.Lock()
		c.record("success", fmt.Sprintf("已下载并校验 %s，重启后生效", st.Selected.Tag))
		c.mu.Unlock()
	}
	return st, err
}

// RestartToUpdate completes a staged update and relaunches the desktop app.
func (c *Controller) RestartToUpdate() error {
	c.mu.Lock()
	upd := c.upd
	c.mu.Unlock()
	if upd == nil {
		return errors.New("更新服务不可用")
	}
	return upd.Restart()
}

// OpenReleasePage opens the GitHub Release page for tag (or latest) in the default browser.
func (c *Controller) OpenReleasePage(tag string) error {
	c.mu.Lock()
	upd := c.upd
	c.mu.Unlock()
	if upd == nil {
		return errors.New("更新服务不可用")
	}
	return upd.OpenReleasePage(tag)
}

// Shutdown stops all background listeners, discovery, and peer connections on app exit.
func Shutdown(c *Controller) {
	c.CancelConnect()
	c.mu.Lock()
	cancel := c.bgCancel
	done := c.bgDone
	updCancel := c.updCancel
	c.mu.Unlock()
	if updCancel != nil {
		updCancel()
	}
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(4 * time.Second):
		}
	}
}

func (c *Controller) onPeer(p matrix.PeerInfo) {
	c.mu.Lock()
	var (
		updatedLayout  share.Layout
		updatedPresets []matrix.LayoutPreset
		needPush       bool
		node           = c.node
	)
	if p.Connected {
		if r := c.status.Recovery; r != nil && r.Name == p.Name {
			c.status.Recovery = &LinkRecovery{Name: p.Name, State: "restored"}
			c.recoveredAt = time.Now()
		}
		c.record("success", fmt.Sprintf("%s (%s) 已互联", p.Name, p.OS))
		if p.Width > 0 && p.Height > 0 && c.syncDeviceResolutionLocked(p.Name, p.Width, p.Height) {
			_ = saveConfig(c.dir, c.config)
			updatedLayout = matrix.CloneLayout(c.config.Layout)
			updatedPresets = cloneLayoutPresets(c.config.LayoutPresets)
			needPush = true
		}
	} else if p.TimedOut {
		c.status.Recovery = &LinkRecovery{Name: p.Name, State: "lost"}
		c.record("error", p.Name+" 响应超时，已停止转发输入")
	} else {
		if r := c.status.Recovery; r != nil && r.Name == p.Name {
			c.status.Recovery = nil
		}
		c.record("info", p.Name+" 已断开")
	}
	c.mu.Unlock()
	if needPush && node != nil {
		node.SetLayoutPresets(updatedPresets)
		node.UpdateLayout(updatedLayout)
	}
}

func (c *Controller) syncDeviceResolutionLocked(name string, w, h int) bool {
	if name == "" || w <= 0 || h <= 0 {
		return false
	}
	sizes := map[string][2]int{name: {w, h}}
	changed := false
	if _, ok := c.config.Layout.Screens[name]; ok {
		prev, had := c.config.Layout.Rects[name]
		if !c.config.Layout.HasCompleteRects() || !had || prev.W != w || prev.H != h {
			c.config.Layout.Rects = c.config.Layout.ResolveRects(sizes)
			c.status.Layout = matrix.CloneLayout(c.config.Layout)
			changed = true
		}
	}
	for i := range c.config.LayoutPresets {
		lp := &c.config.LayoutPresets[i]
		if _, ok := lp.Layout.Screens[name]; !ok {
			continue
		}
		prev, had := lp.Layout.Rects[name]
		if !lp.Layout.HasCompleteRects() || !had || prev.W != w || prev.H != h {
			lp.Layout.Rects = lp.Layout.ResolveRects(sizes)
			changed = true
		}
	}
	return changed
}

func (c *Controller) onRouting(r matrix.RoutingState, ptrFocus, keyFocus string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.Routing = r.Clone()
	c.status.Routing = r.Clone()
	c.status.Focus = ptrFocus
	c.status.KeyboardFocus = keyFocus
}

func (c *Controller) onLayout(l share.Layout, activeID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.config.Layout = matrix.CloneLayout(l)
	c.config.ActiveLayoutID = activeID
	c.status.Layout = matrix.CloneLayout(l)
	c.status.ActiveLayoutID = activeID
	_ = saveConfig(c.dir, c.config)
}

type logSink struct{ controller *Controller }

func (s logSink) Write(p []byte) (int, error) {
	text := strings.TrimSpace(string(p))
	level := "info"
	if strings.HasPrefix(text, "peer ") || strings.HasPrefix(text, "audio ") {
		level = "error"
	}
	s.controller.mu.Lock()
	s.controller.record(level, text)
	s.controller.mu.Unlock()
	return len(p), nil
}

func (c *Controller) record(level, text string) {
	if len(c.status.Records) == 100 {
		copy(c.status.Records, c.status.Records[1:])
		c.status.Records = c.status.Records[:99]
	}
	c.status.Records = append(c.status.Records, Record{Time: time.Now().Format("15:04:05"), Text: text, Level: level})
}

func clonePresets(src []matrix.Preset) []matrix.Preset {
	out := make([]matrix.Preset, len(src))
	for i, p := range src {
		out[i] = p.Clone()
	}
	return out
}

func cloneLayoutPresets(src []matrix.LayoutPreset) []matrix.LayoutPreset {
	out := make([]matrix.LayoutPreset, len(src))
	for i, lp := range src {
		out[i] = lp.Clone()
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func addresses() []string {
	out := []string{}
	if list, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range list {
			ip, _, err := net.ParseCIDR(addr.String())
			if err == nil && ip.To4() != nil && ip.IsGlobalUnicast() {
				out = append(out, ip.String())
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
