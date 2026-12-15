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
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"deskflow-go/internal/desktop"
	"deskflow-go/internal/protocol"
	"deskflow-go/internal/share"
	"deskflow-go/internal/transport"

	"github.com/egoist/mygo"
)

type DeviceStatus struct {
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Protocol uint16 `json:"protocol"`
}

type Record struct {
	Time  string `json:"time"`
	Text  string `json:"text"`
	Level string `json:"level"`
}

type Status struct {
	Phase    string                  `json:"phase"`
	Focus    string                  `json:"focus"`
	Error    string                  `json:"error"`
	Address  string                  `json:"address"`
	Protocol uint16                  `json:"protocol"`
	Local    DeviceStatus            `json:"local"`
	Peers    map[string]DeviceStatus `json:"peers"`
	Records  []Record                `json:"records"`
}

type Workspace struct {
	Config      Config   `json:"config"`
	Fingerprint string   `json:"fingerprint"`
	Addresses   []string `json:"addresses"`
	Status      Status   `json:"status"`
}

type Controller struct {
	mu                  sync.Mutex
	dir, cert, key, pin string
	ips                 []string
	config              Config
	status              Status
	focus               atomic.Value
	openPanel           func()
	cancel              context.CancelFunc
	done                chan struct{}
}

func Open(dir string) (*Controller, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	cfg, err := loadConfig(dir)
	if err != nil {
		return nil, err
	}
	cert, key, pin, err := identity(dir, cfg.Layout.Primary)
	if err != nil {
		return nil, err
	}
	return &Controller{
		dir: dir, cert: cert, key: key, pin: pin, ips: addresses(), config: cfg,
		status: Status{Phase: "idle", Peers: make(map[string]DeviceStatus), Records: []Record{}},
	}, nil
}

func (c *Controller) Workspace() Workspace {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg := c.config
	cfg.Layout.Screens = maps.Clone(cfg.Layout.Screens)
	return Workspace{cfg, c.pin, slices.Clone(c.ips), c.snapshot()}
}

func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshot()
}

func (c *Controller) snapshot() Status {
	status := c.status
	status.Focus, _ = c.focus.Load().(string)
	status.Records = slices.Clone(status.Records)
	status.Peers = maps.Clone(status.Peers)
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

func (c *Controller) Save(cfg Config) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		return errors.New("请先停止当前连接")
	}
	return c.save(cfg)
}

func (c *Controller) save(cfg Config) error {
	if err := cfg.clean(); err != nil {
		return err
	}
	if err := saveConfig(c.dir, cfg); err != nil {
		return err
	}
	c.config = cfg
	c.config.Layout.Screens = maps.Clone(cfg.Layout.Screens)
	return nil
}

func (c *Controller) Start(cfg Config) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		return errors.New("连接已在运行")
	}
	if err := cfg.clean(); err != nil {
		return err
	}
	var connection *tls.Config
	var err error
	if cfg.Mode == "host" {
		pins, parseErr := transport.ParsePins(cfg.TrustedClients)
		if parseErr != nil || len(pins) == 0 {
			return errors.New("请在连接设置中填入受信任客户端的 SHA-256 指纹")
		}
		connection, err = transport.ServerConfig(c.cert, c.key, pins, false)
	} else {
		if !share.ValidName(cfg.Name) {
			return errors.New("请输入主机布局中对应的屏幕名称")
		}
		if _, _, err := net.SplitHostPort(cfg.Server); err != nil {
			return errors.New("请输入主机地址和端口，例如 192.168.1.10:24800")
		}
		pins, parseErr := transport.ParsePins(cfg.TrustedServer)
		if parseErr != nil || len(pins) != 1 {
			return errors.New("请输入主机的 SHA-256 指纹")
		}
		connection, err = transport.ClientConfig(c.cert, c.key, pins)
	}
	if err != nil {
		return err
	}
	device, err := desktop.Open(cfg.Clipboard)
	if err != nil {
		return err
	}
	var listener net.Listener
	addr := cfg.Server
	phase := "connecting"
	if cfg.Mode == "host" {
		raw, err := net.Listen("tcp", cfg.Listen)
		if err != nil {
			device.Close()
			return fmt.Errorf("无法监听 %s: %w", cfg.Listen, err)
		}
		listener = tls.NewListener(raw, connection)
		addr = raw.Addr().String()
		phase = "listening"
	}
	if err := c.save(cfg); err != nil {
		if listener != nil {
			listener.Close()
		}
		device.Close()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.cancel, c.done = cancel, done
	bounds := device.Bounds()
	c.status.Phase, c.status.Address, c.status.Error = phase, addr, ""
	c.status.Protocol = 0
	c.status.Local = DeviceStatus{Width: bounds.W, Height: bounds.H}
	clear(c.status.Peers)
	action := "开始连接"
	if listener != nil {
		c.focus.Store(cfg.Layout.Primary)
		action = "共享已启动"
	}
	c.record("info", action+" · "+addr)
	logger := log.New(logSink{c}, "", 0)
	openPanel := c.openPanel
	go func() {
		defer close(done)
		defer cancel()
		var runErr error
		if listener != nil {
			observer := share.ServerObserver{Peer: c.peerStatus, Focus: func(name string) { c.focus.Store(name) }, OpenPanel: openPanel}
			runErr = share.Serve(ctx, listener, device, cfg.Layout, protocol.MagicBarrier, cfg.Clipboard, logger, observer)
			listener.Close()
		} else {
			runErr = share.Connect(ctx, cfg.Server, cfg.Name, connection, device, cfg.Clipboard, true, logger, c.clientStatus)
		}
		device.Close()
		c.mu.Lock()
		defer c.mu.Unlock()
		clear(c.status.Peers)
		c.focus.Store("")
		c.status.Phase, c.status.Address, c.status.Protocol = "idle", "", 0
		if runErr != nil {
			c.status.Error = runErr.Error()
			c.record("error", runErr.Error())
		} else {
			c.status.Error = ""
			c.record("info", "连接已停止")
		}
		c.cancel, c.done = nil, nil
	}()
	return nil
}

func (c *Controller) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.status.Phase = "stopping"
		c.cancel()
	}
}

// Shutdown is called after the desktop event loop exits.
func Shutdown(c *Controller) {
	c.Stop()
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(4 * time.Second):
		}
	}
}

func (c *Controller) peerStatus(p share.PeerStatus) {
	c.mu.Lock()
	defer c.mu.Unlock()
	old, exists := c.status.Peers[p.Name]
	if p.Connected {
		c.status.Peers[p.Name] = DeviceStatus{Width: p.Bounds.W, Height: p.Bounds.H, Protocol: p.Minor}
		if !exists {
			c.record("success", p.Name+" 已连接")
		} else if old.Width != p.Bounds.W || old.Height != p.Bounds.H {
			c.record("info", p.Name+" 更新了屏幕尺寸")
		}
	} else if exists {
		delete(c.status.Peers, p.Name)
		c.record("info", p.Name+" 已断开")
	}
}

func (c *Controller) clientStatus(s share.ConnectionStatus) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.Phase == "stopping" {
		return
	}
	c.status.Phase, c.status.Protocol = s.Phase, s.Minor
	if s.Err != nil {
		c.status.Error = s.Err.Error()
	} else if s.Phase == "connected" {
		c.status.Error = ""
		c.record("success", "已连接到主机 · 协议 1."+strconv.Itoa(int(s.Minor)))
	}
}

type logSink struct{ controller *Controller }

func (s logSink) Write(p []byte) (int, error) {
	text := strings.TrimSpace(string(p))
	level := "info"
	if strings.HasPrefix(text, "peer ") || strings.HasPrefix(text, "connection ended") {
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
