// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"strings"
	"time"

	"deskflow-go/internal/protocol"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

type selectionResult struct {
	text string
	err  error
}

type selectionRequest struct {
	write  bool
	text   string
	result chan selectionResult
}

type xClipboard struct {
	conn                               *xgb.Conn
	root, owner                        xproto.Window
	clipboard, utf8, targets, property xproto.Atom
	request                            chan selectionRequest
	stop, done                         chan struct{}
}

func openXClipboard() (*xClipboard, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	c := &xClipboard{conn: conn, root: xproto.Setup(conn).DefaultScreen(conn).Root,
		request: make(chan selectionRequest), stop: make(chan struct{}), done: make(chan struct{})}
	for _, atom := range []struct {
		name string
		id   *xproto.Atom
	}{
		{"CLIPBOARD", &c.clipboard}, {"UTF8_STRING", &c.utf8}, {"TARGETS", &c.targets}, {"DESKFLOW_GO_SELECTION", &c.property},
	} {
		reply, err := xproto.InternAtom(conn, false, uint16(len(atom.name)), atom.name).Reply()
		if err != nil {
			conn.Close()
			return nil, err
		}
		*atom.id = reply.Atom
	}
	c.owner, err = c.window()
	if err != nil {
		conn.Close()
		return nil, err
	}
	go c.loop()
	return c, nil
}

func (c *xClipboard) window() (xproto.Window, error) {
	id, err := c.conn.NewId()
	if err != nil {
		return 0, err
	}
	w := xproto.Window(id)
	err = xproto.CreateWindowChecked(c.conn, 0, w, c.root, 0, 0, 1, 1, 0, xproto.WindowClassInputOnly, 0, 0, nil).Check()
	return w, err
}

func (c *xClipboard) close() {
	close(c.stop)
	<-c.done
}

func (c *xClipboard) call(write bool, text string) (string, error) {
	reply := make(chan selectionResult, 1)
	select {
	case c.request <- selectionRequest{write, text, reply}:
	case <-c.done:
		return "", ErrNoText
	}
	select {
	case r := <-reply:
		return r.text, r.err
	case <-c.done:
		return "", ErrNoText
	}
}

func (c *xClipboard) loop() {
	defer close(c.done)
	defer c.conn.Close()
	events := make(chan xgb.Event, 16)
	go func() {
		defer close(events)
		for {
			e, err := c.conn.WaitForEvent()
			if e == nil && err == nil {
				return
			}
			select {
			case events <- e:
			case <-c.stop:
				return
			}
		}
	}()
	var owned bool
	var local string
	var pending selectionRequest
	var readWindow xproto.Window
	var target xproto.Atom
	var timeout <-chan time.Time
	var timer *time.Timer
	finish := func(result selectionResult) {
		if readWindow == 0 {
			return
		}
		timer.Stop()
		xproto.DestroyWindow(c.conn, readWindow)
		pending.result <- result
		readWindow, timeout = 0, nil
	}
	defer func() { finish(selectionResult{err: ErrNoText}) }()
	for {
		in := c.request
		if readWindow != 0 {
			in = nil
		}
		select {
		case <-c.stop:
			return
		case <-timeout:
			finish(selectionResult{err: ErrNoText})
		case req := <-in:
			if req.write {
				err := xproto.SetSelectionOwnerChecked(c.conn, c.owner, c.clipboard, xproto.TimeCurrentTime).Check()
				if err == nil {
					owned, local = true, req.text
				}
				req.result <- selectionResult{err: err}
				continue
			}
			reply, err := xproto.GetSelectionOwner(c.conn, c.clipboard).Reply()
			if err != nil || reply.Owner == 0 {
				req.result <- selectionResult{err: ErrNoText}
				continue
			}
			if reply.Owner == c.owner && owned {
				req.result <- selectionResult{text: local}
				continue
			}
			w, err := c.window()
			if err != nil {
				req.result <- selectionResult{err: err}
				continue
			}
			readWindow, pending, target = w, req, c.utf8
			timer = time.NewTimer(250 * time.Millisecond)
			timeout = timer.C
			xproto.ConvertSelection(c.conn, w, c.clipboard, target, c.property, xproto.TimeCurrentTime)
		case raw, ok := <-events:
			if !ok {
				return
			}
			switch e := raw.(type) {
			case xproto.SelectionClearEvent:
				if e.Selection == c.clipboard {
					owned = false
				}
			case xproto.SelectionRequestEvent:
				c.reply(e, owned, local)
			case xproto.SelectionNotifyEvent:
				if readWindow == 0 || e.Requestor != readWindow || e.Selection != c.clipboard || e.Target != target {
					continue
				}
				if e.Property == 0 && target == c.utf8 {
					target = xproto.AtomString
					xproto.ConvertSelection(c.conn, readWindow, c.clipboard, target, c.property, xproto.TimeCurrentTime)
					continue
				}
				finish(c.read(e))
			}
		}
	}
}

func (c *xClipboard) read(e xproto.SelectionNotifyEvent) selectionResult {
	if e.Property != c.property {
		return selectionResult{err: ErrNoText}
	}
	response, err := xproto.GetProperty(c.conn, true, e.Requestor, e.Property, e.Target, 0, protocol.MaxText/4+1).Reply()
	if err != nil || response.Type != e.Target || response.Format != 8 || response.BytesAfter != 0 {
		return selectionResult{err: ErrNoText}
	}
	text := string(response.Value)
	if e.Target == xproto.AtomString {
		var decoded strings.Builder
		for _, b := range response.Value {
			decoded.WriteRune(rune(b))
		}
		text = decoded.String()
	}
	if !protocol.ValidText(text) {
		return selectionResult{err: ErrNoText}
	}
	return selectionResult{text: text}
}

func (c *xClipboard) reply(e xproto.SelectionRequestEvent, owned bool, text string) {
	property := e.Property
	if property == 0 {
		property = e.Target
	}
	var data []byte
	var typ xproto.Atom
	format := byte(8)
	if owned && e.Selection == c.clipboard {
		switch e.Target {
		case c.targets:
			data = make([]byte, 12)
			for i, atom := range [...]xproto.Atom{c.targets, c.utf8, xproto.AtomString} {
				xgb.Put32(data[i*4:], uint32(atom))
			}
			typ, format = xproto.AtomAtom, 32
		case c.utf8:
			data, typ = []byte(text), c.utf8
		case xproto.AtomString:
			typ = xproto.AtomString
			for _, r := range text {
				if r > 255 {
					r = '?'
				}
				data = append(data, byte(r))
			}
		}
	}
	if typ == 0 {
		property = 0
	} else {
		xproto.ChangeProperty(c.conn, xproto.PropModeReplace, e.Requestor, property, typ, format, uint32(len(data))*8/uint32(format), data)
	}
	notify := xproto.SelectionNotifyEvent{Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target, Property: property}
	xproto.SendEvent(c.conn, false, e.Requestor, 0, string(notify.Bytes()))
}
