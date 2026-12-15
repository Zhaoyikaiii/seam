// SPDX-License-Identifier: GPL-2.0-only

package share

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"

	"deskflow-go/internal/desktop"
	"deskflow-go/internal/protocol"
)

const (
	handshakeTimeout  = 8 * time.Second
	heartbeatInterval = 3 * time.Second
	heartbeatTimeout  = 15 * time.Second
	writeTimeout      = 3 * time.Second
)

type PeerStatus struct {
	Name      string
	Bounds    protocol.Rect
	Minor     uint16
	Connected bool
}

type ServerObserver struct {
	Peer func(PeerStatus)
	// Focus runs on the capture thread when control moves between desktops.
	Focus func(string)
	// OpenPanel handles the desktop shortcut on the capture thread.
	OpenPanel func()
}

func Serve(ctx context.Context, listener net.Listener, device desktop.Desktop, layout Layout, magic string, clipboard bool, logger *log.Logger, observers ...ServerObserver) error {
	if err := layout.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	routes := newRouter(layout, device.Bounds(), clipboard)
	if len(observers) != 0 {
		routes.onFocus = func(name string) {
			for _, observer := range observers {
				if observer.Focus != nil {
					observer.Focus(name)
				}
			}
		}
		for _, observer := range observers {
			if observer.OpenPanel != nil {
				routes.onPanel = observer.OpenPanel
				break
			}
		}
	}
	accepted := make(chan error, 1)
	go func() {
		accepted <- acceptPeers(ctx, listener, device, routes, magic, logger, observers)
		cancel()
	}()
	var clip sync.WaitGroup
	if clipboard {
		clip.Add(1)
		go func() {
			defer clip.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job := <-routes.clipboard:
					if content, err := device.ReadClipboard(); err == nil && protocol.ValidText(content) {
						job.dest.queue.update(clipboardUpdate{content, job.seq, true})
					}
				}
			}
		}()
	}
	err := device.Capture(ctx, routes.handle)
	cancel()
	acceptErr := <-accepted
	clip.Wait()
	return errors.Join(err, acceptErr)
}

func acceptPeers(parent context.Context, listener net.Listener, device desktop.Desktop, routes *router, magic string, logger *log.Logger, observers []ServerObserver) error {
	ctx, cancel := context.WithCancel(parent)
	var peers sync.WaitGroup
	defer peers.Wait()
	defer cancel()
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	slots := make(chan struct{}, 64)
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.Close()
			continue
		}
		peers.Add(1)
		go func() {
			defer peers.Done()
			defer func() { <-slots }()
			if err := servePeer(ctx, conn, device, routes, magic, logger, observers); err != nil && !errors.Is(err, io.EOF) && ctx.Err() == nil {
				logger.Printf("peer %s: %v", conn.RemoteAddr(), err)
			}
		}()
	}
}

func servePeer(parent context.Context, conn net.Conn, device desktop.Desktop, routes *router, magic string, logger *log.Logger, observers []ServerObserver) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	defer stop()
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return err
	}
	reader, writer := protocol.NewReader(conn), protocol.NewWriter(conn)
	if err := writer.Write(magic, protocol.Hello(1, protocol.MaxMinor, "")); err != nil {
		return err
	}
	raw, err := reader.Next(15 + protocol.MaxName)
	if err != nil {
		return err
	}
	_, minor, name, err := protocol.ParseHello(raw, true)
	if err != nil || minor > protocol.MaxMinor {
		_ = writer.Write("EICV", protocol.Hello(1, protocol.MaxMinor, ""))
		return fmt.Errorf("invalid hello reply: %w", errors.Join(err, protocol.ErrPacket))
	}
	if _, allowed := routes.layout.Screens[name]; !allowed || name == routes.layout.Primary {
		_ = writer.Write("EUNK", nil)
		return fmt.Errorf("unknown screen %q", name)
	}
	if err := writer.Write("QINF", nil); err != nil {
		return err
	}
	geometry, err := readGeometry(reader)
	if err != nil {
		return err
	}
	p := &peer{name: name, rect: geometry, queue: newOutbox()}
	if !routes.add(p) {
		_ = writer.Write("EBSY", nil)
		return fmt.Errorf("screen %q already connected", name)
	}
	defer func() {
		p.queue.close()
		if routes.remove(p) {
			device.Wake()
		}
	}()
	if err := writer.Write("CIAK", nil); err != nil {
		return err
	}
	options := protocol.BE.AppendUint32(nil, 4)
	options = append(options, "CLPS"...)
	enabled := uint32(0)
	if routes.clipboard != nil {
		enabled = 1
	}
	options = protocol.BE.AppendUint32(options, enabled)
	options = append(options, "CLSZ"...)
	options = protocol.BE.AppendUint32(options, 65)
	if err := writer.Write("DSOP", options); err != nil {
		return err
	}
	if err := conn.SetReadDeadline(time.Now().Add(heartbeatTimeout)); err != nil {
		return err
	}
	logger.Printf("screen %q connected using protocol 1.%d", name, minor)
	observe := func(rect protocol.Rect, connected bool) {
		for _, observer := range observers {
			if observer.Peer != nil {
				observer.Peer(PeerStatus{Name: name, Bounds: rect, Minor: minor, Connected: connected})
			}
		}
	}
	observe(geometry, true)
	defer observe(protocol.Rect{}, false)
	outputDone := make(chan error, 1)
	go func() {
		outputDone <- writePeer(ctx, conn, writer, p, minor)
		cancel()
	}()
	err = readPeer(conn, reader, device, routes, p, observe)
	cancel()
	outputErr := <-outputDone
	logger.Printf("screen %q disconnected", name)
	if outputErr != nil && parent.Err() == nil && !errors.Is(outputErr, context.Canceled) {
		return outputErr
	}
	if errors.Is(err, net.ErrClosed) || ctx.Err() != nil && parent.Err() != nil {
		return nil
	}
	return err
}

func readGeometry(reader *protocol.Reader) (protocol.Rect, error) {
	for {
		raw, err := reader.Next(64)
		if err != nil {
			return protocol.Rect{}, err
		}
		code, body := protocol.Parts(raw)
		switch code {
		case "DINF":
			return protocol.ParseScreenInfo(body)
		case "CALV", "CNOP":
			continue
		default:
			return protocol.Rect{}, fmt.Errorf("%w: expected screen info, got %s", protocol.ErrPacket, code)
		}
	}
}

func readPeer(conn net.Conn, reader *protocol.Reader, device desktop.Desktop, routes *router, p *peer, observe func(protocol.Rect, bool)) error {
	var clipboard protocol.Clipboard
	for {
		raw, err := reader.Next(protocol.MaxFrame)
		if err != nil {
			return err
		}
		code, body := protocol.Parts(raw)
		switch code {
		case "CALV":
			if err := conn.SetReadDeadline(time.Now().Add(heartbeatTimeout)); err != nil {
				return err
			}
		case "DINF":
			rect, err := protocol.ParseScreenInfo(body)
			if err != nil {
				return err
			}
			routes.resize(p, rect)
			p.queue.acknowledge()
			observe(rect, true)
		case "DCLP":
			if routes.clipboard == nil {
				continue
			}
			contents, seq, ready, err := clipboard.Push(body)
			if err != nil {
				return err
			}
			if ready {
				dest, next, valid := routes.clipboardTarget(p, seq)
				if valid {
					_ = device.WriteClipboard(contents)
					if dest != nil {
						dest.queue.update(clipboardUpdate{contents, next, true})
					}
				}
			}
		case "CCLP", "CNOP", "LSYN", "SECN", "DFTR", "DDRG":
		case "CBYE":
			return io.EOF
		default:
			return fmt.Errorf("%w: unexpected client message %s", protocol.ErrPacket, code)
		}
	}
}

func writePeer(ctx context.Context, conn net.Conn, writer *protocol.Writer, p *peer, minor uint16) error {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	var items [32]protocol.Event
	buf := make([]byte, 0, 1024)
	clipBuf := []byte(nil)
	var deadline time.Time
	var entered uint32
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
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := send(protocol.Frame(buf[:0], "CALV", nil)); err != nil {
				return err
			}
		case <-p.queue.ready:
			for {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				n, update, ack, open := p.queue.pop(items[:])
				if !open {
					return errors.New("outbound input queue overflow")
				}
				buf = buf[:0]
				if ack {
					buf = protocol.Frame(buf, "CIAK", nil)
				}
				for _, e := range items[:n] {
					buf = protocol.AppendEvent(buf, e, minor)
					if e.Kind == protocol.Enter || e.Kind == protocol.Leave {
						entered = e.Seq
					}
				}
				if len(buf) > 0 {
					if err := send(buf); err != nil {
						return err
					}
				}
				if update.valid && update.seq == entered {
					clipBuf = protocol.ClipboardFrames(clipBuf[:0], update.text, 0)
					if err := send(clipBuf); err != nil {
						return err
					}
				}
				if n < len(items) {
					break
				}
			}
		}
	}
}
