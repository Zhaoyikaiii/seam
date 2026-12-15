// SPDX-License-Identifier: GPL-2.0-only

package share

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"time"

	"seam/internal/desktop"
	"seam/internal/protocol"
)

type ConnectionStatus struct {
	Phase string
	Minor uint16
	Err   error
}

func Connect(ctx context.Context, address, name string, config *tls.Config, device desktop.Desktop, clipboard, reconnect bool, logger *log.Logger, observers ...func(ConnectionStatus)) error {
	observe := func(status ConnectionStatus) {
		for _, observer := range observers {
			observer(status)
		}
	}
	for delay := time.Second; ; delay = min(delay*2, 10*time.Second) {
		start := time.Now()
		observe(ConnectionStatus{Phase: "connecting"})
		err := dialSession(ctx, address, name, config, device, clipboard, logger, observe)
		if ctx.Err() != nil {
			return nil
		}
		if !reconnect {
			return err
		}
		if time.Since(start) > heartbeatTimeout {
			delay = time.Second
		}
		observe(ConnectionStatus{Phase: "retrying", Err: err})
		logger.Printf("connection ended (%v); retrying in %s", err, delay)
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil
		}
	}
}

func dialSession(ctx context.Context, address, name string, config *tls.Config, device desktop.Desktop, clipboard bool, logger *log.Logger, observe func(ConnectionStatus)) error {
	dialer := &net.Dialer{Timeout: handshakeTimeout}
	var conn net.Conn
	var err error
	if config == nil {
		conn, err = dialer.DialContext(ctx, "tcp", address)
	} else {
		d := tls.Dialer{NetDialer: dialer, Config: config}
		conn, err = d.DialContext(ctx, "tcp", address)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	defer stop()
	return clientSession(conn, name, device, clipboard, logger, observe)
}

func clientSession(conn net.Conn, name string, device desktop.Desktop, clipboard bool, logger *log.Logger, observe func(ConnectionStatus)) error {
	if err := conn.SetDeadline(time.Now().Add(handshakeTimeout)); err != nil {
		return err
	}
	reader, writer := protocol.NewReader(conn), protocol.NewWriter(conn)
	raw, err := reader.Next(64)
	if err != nil {
		return err
	}
	magic, minor, _, err := protocol.ParseHello(raw, false)
	if err != nil {
		return err
	}
	minor = min(minor, protocol.MaxMinor)
	if err := writer.Write(magic, protocol.Hello(1, minor, name)); err != nil {
		return err
	}

	var rx protocol.Clipboard
	var seq uint32
	var lastText string
	var lastKnown, ready, active bool
	keys := make(map[uint16]protocol.Event)
	buttons := make(map[uint16]protocol.Event)
	release := func() {
		for _, e := range keys {
			e.Kind = protocol.KeyUp
			e.Mods = 0
			_ = device.Inject(e)
		}
		for _, e := range buttons {
			e.Kind = protocol.ButtonUp
			_ = device.Inject(e)
		}
		clear(keys)
		clear(buttons)
	}
	defer release()
	dim := device.Bounds()
	optionsAllow := true
	clipboardMax := uint32(65)
	send := func(code string, body []byte) error {
		if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
			return err
		}
		return writer.Write(code, body)
	}
	for {
		raw, err := reader.Next(protocol.MaxFrame)
		if err != nil {
			return err
		}
		code, body := protocol.Parts(raw)
		switch code {
		case "QINF":
			if err := send("DINF", protocol.ScreenInfo(dim, dim.Center())); err != nil {
				return err
			}
			continue
		case "CIAK", "CNOP", "CCLP", "LSYN", "SECN", "CSEC", "DFTR", "DDRG":
			continue
		case "CROP":
			optionsAllow, clipboardMax = true, 65
			continue
		case "CALV":
			if ready {
				if err := conn.SetReadDeadline(time.Now().Add(heartbeatTimeout)); err != nil {
					return err
				}
			}
			if err := send("CALV", nil); err != nil {
				return err
			}
			continue
		case "DSOP":
			if len(body) < 4 || (len(body)-4)%8 != 0 || protocol.BE.Uint32(body) != uint32((len(body)-4)/4) {
				return fmt.Errorf("%w: server options", protocol.ErrPacket)
			}
			for p := body[4:]; len(p) > 0; p = p[8:] {
				switch string(p[:4]) {
				case "CLPS":
					optionsAllow = protocol.BE.Uint32(p[4:]) != 0
				case "CLSZ":
					clipboardMax = protocol.BE.Uint32(p[4:])
				}
			}
			if !ready {
				if clipboard && optionsAllow {
					lastText, err = device.ReadClipboard()
					lastKnown = err == nil
				}
				logger.Printf("connected using protocol 1.%d as %q", minor, name)
				observe(ConnectionStatus{Phase: "connected", Minor: minor})
				ready = true
				if err := conn.SetReadDeadline(time.Now().Add(heartbeatTimeout)); err != nil {
					return err
				}
			}
			continue
		case "DCLP":
			if ready && clipboard && optionsAllow && clipboardMax > 0 {
				text, _, complete, err := rx.Push(body)
				if err != nil {
					return err
				}
				if complete {
					if err := device.WriteClipboard(text); err == nil {
						lastText, lastKnown = text, true
					}
				}
			}
			continue
		case "CBYE":
			return io.EOF
		case "EUNK":
			return errors.New("screen name is not configured on server")
		case "EBSY":
			return errors.New("screen name is already connected")
		case "EICV", "EBAD":
			return fmt.Errorf("server rejected connection (%s)", raw[:4])
		}
		e, ok, err := protocol.ParseEvent(code, body, minor)
		if err != nil {
			return fmt.Errorf("%s: %w", raw[:4], err)
		}
		if !ready || !ok {
			return fmt.Errorf("%w: unexpected server message %s", protocol.ErrPacket, raw[:4])
		}
		switch e.Kind {
		case protocol.Enter:
			release()
			seq, active = e.Seq, true
			if err := device.Inject(protocol.Event{Kind: protocol.Move, Point: dim.Clamp(e.Point)}); err != nil {
				return err
			}
		case protocol.Leave:
			release()
			if !active {
				continue
			}
			active = false
			if clipboard && optionsAllow && clipboardMax > 0 {
				text, err := device.ReadClipboard()
				if err == nil && protocol.ValidText(text) && (!lastKnown || text != lastText) &&
					uint64(len(text)+12) <= uint64(clipboardMax)*1024 {
					if err := conn.SetWriteDeadline(time.Now().Add(writeTimeout)); err != nil {
						return err
					}
					if err := writer.Batch(protocol.ClipboardFrames(nil, text, seq)); err != nil {
						return err
					}
					lastText, lastKnown = text, true
				}
			}
		default:
			if !active {
				continue
			}
			switch e.Kind {
			case protocol.Move:
				e.Point = dim.Clamp(e.Point)
			case protocol.KeyUp, protocol.KeyRepeat:
				down, exists := keys[e.ID]
				if !exists {
					continue
				}
				e.Key = down.Key
				e.Count = min(e.Count, 64)
			case protocol.ButtonUp:
				if _, exists := buttons[e.ID]; !exists {
					continue
				}
			}
			if err := device.Inject(e); err != nil {
				return err
			}
			switch e.Kind {
			case protocol.KeyDown:
				keys[e.ID] = e
			case protocol.KeyUp:
				delete(keys, e.ID)
			case protocol.ButtonDown:
				buttons[e.ID] = e
			case protocol.ButtonUp:
				delete(buttons, e.ID)
			}
		}
	}
}
