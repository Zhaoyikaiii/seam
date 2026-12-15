// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"deskflow-go/internal/protocol"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

type xDesktop struct {
	conn                 *xgb.Conn
	root                 xproto.Window
	rect                 protocol.Rect
	wake                 chan struct{}
	clip                 *xClipboard
	first                byte
	stride               int
	symbols              []xproto.Keysym
	codes                map[uint16]byte
	injected             map[uint16]byte
	horizontal, vertical int
}

func Open(clipboard bool) (Desktop, error) {
	if os.Getenv("XDG_SESSION_TYPE") == "wayland" {
		return nil, errors.New("Linux desktop sharing requires an Xorg session")
	}
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("open X11 display: %w", err)
	}
	d := &xDesktop{conn: conn, wake: make(chan struct{}, 1), injected: make(map[uint16]byte)}
	screen := xproto.Setup(conn).DefaultScreen(conn)
	d.root = screen.Root
	d.rect = protocol.Rect{W: int(screen.WidthInPixels), H: int(screen.HeightInPixels)}
	if !d.rect.Valid() {
		conn.Close()
		return nil, errors.New("unsupported X11 screen size")
	}
	if err := xtest.Init(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("initialize XTEST: %w", err)
	}
	if err := d.loadKeys(); err != nil {
		conn.Close()
		return nil, err
	}
	if clipboard {
		d.clip, err = openXClipboard()
		if err != nil {
			conn.Close()
			return nil, err
		}
	}
	return d, nil
}

func (d *xDesktop) Bounds() protocol.Rect { return d.rect }

func (d *xDesktop) Close() {
	if d.clip != nil {
		d.clip.close()
	}
	d.conn.Close()
}

func (d *xDesktop) Wake() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *xDesktop) ReadClipboard() (string, error) {
	if d.clip == nil {
		return "", ErrNoText
	}
	return d.clip.call(false, "")
}
func (d *xDesktop) WriteClipboard(text string) error {
	if d.clip == nil || !protocol.ValidText(text) {
		return ErrNoText
	}
	_, err := d.clip.call(true, text)
	return err
}

func (d *xDesktop) blankCursor() (xproto.Cursor, error) {
	id, err := d.conn.NewId()
	if err != nil {
		return 0, err
	}
	pixmap := xproto.Pixmap(id)
	if err := xproto.CreatePixmapChecked(d.conn, 1, pixmap, xproto.Drawable(d.root), 1, 1).Check(); err != nil {
		return 0, err
	}
	defer xproto.FreePixmap(d.conn, pixmap)
	id, err = d.conn.NewId()
	if err != nil {
		return 0, err
	}
	gc := xproto.Gcontext(id)
	if err := xproto.CreateGCChecked(d.conn, gc, xproto.Drawable(pixmap), xproto.GcForeground, []uint32{0}).Check(); err != nil {
		return 0, err
	}
	defer xproto.FreeGC(d.conn, gc)
	xproto.PolyFillRectangle(d.conn, xproto.Drawable(pixmap), gc, []xproto.Rectangle{{Width: 1, Height: 1}})
	id, err = d.conn.NewId()
	if err != nil {
		return 0, err
	}
	cursor := xproto.Cursor(id)
	err = xproto.CreateCursorChecked(d.conn, cursor, pixmap, pixmap, 0, 0, 0, 0, 0, 0, 0, 0).Check()
	return cursor, err
}

func (d *xDesktop) grabPointer(cursor xproto.Cursor) bool {
	pointer, err := xproto.GrabPointer(d.conn, false, d.root, xproto.EventMaskPointerMotion|xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease,
		xproto.GrabModeAsync, xproto.GrabModeAsync, d.root, cursor, xproto.TimeCurrentTime).Reply()
	return err == nil && pointer.Status == xproto.GrabStatusSuccess
}

func (d *xDesktop) grabKeyboard() bool {
	keyboard, err := xproto.GrabKeyboard(d.conn, false, d.root, xproto.TimeCurrentTime, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	return err == nil && keyboard.Status == xproto.GrabStatusSuccess
}

func (d *xDesktop) ungrabPointer() {
	xproto.UngrabPointer(d.conn, xproto.TimeCurrentTime)
}

func (d *xDesktop) ungrabKeyboard() {
	xproto.UngrabKeyboard(d.conn, xproto.TimeCurrentTime)
}

func (d *xDesktop) warp(p protocol.Point) {
	xproto.WarpPointer(d.conn, 0, d.root, 0, 0, 0, 0, int16(p.X), int16(p.Y))
}

func (d *xDesktop) Capture(ctx context.Context, handle func(protocol.Event) Decision) error {
	cursor, err := d.blankCursor()
	if err != nil {
		return err
	}
	defer xproto.FreeCursor(d.conn, cursor)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	events := make(chan xgb.Event, 64)
	go func() {
		defer close(events)
		for {
			e, err := d.conn.WaitForEvent()
			if e == nil && err == nil {
				return
			}
			if e == nil {
				continue
			}
			select {
			case events <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	const pollRate = 8 * time.Millisecond
	poll := time.NewTicker(pollRate)
	defer poll.Stop()
	center := d.rect.Center()
	last := protocol.Point{X: -1, Y: -1}
	ptrActive, keyActive, warping := false, false, false
	var pressed [256]uint16
	defer func() {
		if ptrActive {
			d.ungrabPointer()
		}
		if keyActive {
			d.ungrabKeyboard()
		}
		if ptrActive || keyActive {
			if decision := handle(protocol.Event{Kind: protocol.Reset}); decision.Warp {
				d.warp(decision.Point)
			}
		}
	}()
	apply := func(e protocol.Event) {
		decision := handle(e)
		wantPtr, wantKey := decision.PointerActive(), decision.KeyboardActive()
		if wantPtr && !ptrActive {
			if !d.grabPointer(cursor) {
				decision = handle(protocol.Event{Kind: protocol.Reset})
				wantPtr, wantKey = decision.PointerActive(), decision.KeyboardActive()
			} else {
				ptrActive, warping = true, true
				last = e.Point
				d.warp(center)
				poll.Stop()
			}
		} else if ptrActive && !wantPtr {
			d.ungrabPointer()
			ptrActive, warping = false, false
			poll.Reset(pollRate)
		}
		if wantKey && !keyActive {
			if d.grabKeyboard() {
				keyActive = true
			}
		} else if keyActive && !wantKey {
			d.ungrabKeyboard()
			keyActive = false
			clear(pressed[:])
		}
		if decision.Warp {
			last = decision.Point
			d.warp(last)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-d.wake:
			apply(protocol.Event{Kind: protocol.Check})
		case <-poll.C:
			if ptrActive {
				continue
			}
			p, err := xproto.QueryPointer(d.conn, d.root).Reply()
			if err != nil {
				return fmt.Errorf("query X11 pointer: %w", err)
			}
			if !p.SameScreen {
				continue
			}
			point := protocol.Point{X: int(p.RootX), Y: int(p.RootY)}
			if point == last {
				continue
			}
			last = point
			if point.X != 0 && point.Y != 0 && point.X != d.rect.W-1 && point.Y != d.rect.H-1 {
				continue
			}
			keys, err := xproto.QueryKeymap(d.conn).Reply()
			if err != nil {
				return err
			}
			held := p.Mask&0x1f00 != 0
			for _, state := range keys.Keys {
				held = held || state != 0
			}
			apply(protocol.Event{Kind: protocol.Move, Point: point, Held: held})
		case event, ok := <-events:
			if !ok {
				return errors.New("X11 input connection closed")
			}
			if _, ok := event.(xproto.MappingNotifyEvent); ok {
				_ = d.loadKeys()
				continue
			}
			if !ptrActive && !keyActive {
				continue
			}
			switch event := event.(type) {
			case xproto.MotionNotifyEvent:
				point := protocol.Point{X: int(event.RootX), Y: int(event.RootY)}
				if warping && point == center {
					last, warping = center, false
					continue
				}
				move := protocol.Point{X: point.X - last.X, Y: point.Y - last.Y}
				last = point
				if move.X != 0 || move.Y != 0 {
					apply(protocol.Event{Kind: protocol.Relative, Point: move})
				}
				margin := min(100, min(d.rect.W, d.rect.H)/4)
				if ptrActive && !warping && (point.X < margin || point.Y < margin || point.X >= d.rect.W-margin || point.Y >= d.rect.H-margin) {
					warping = true
					d.warp(center)
				}
			case xproto.ButtonPressEvent:
				if e := xButton(byte(event.Detail), true); e.Kind != 0 {
					apply(e)
				}
			case xproto.ButtonReleaseEvent:
				if e := xButton(byte(event.Detail), false); e.Kind != 0 {
					apply(e)
				}
			case xproto.KeyPressEvent:
				code := byte(event.Detail)
				kind, id := protocol.KeyRepeat, pressed[code]
				if id == 0 {
					kind, id = protocol.KeyDown, d.keyID(code, event.State)
					pressed[code] = id
				}
				if id != 0 {
					apply(protocol.Event{Kind: kind, Key: id, ID: uint16(code), Mods: xMods(event.State), Count: 1})
				}
			case xproto.KeyReleaseEvent:
				code := byte(event.Detail)
				id := pressed[code]
				pressed[code] = 0
				if id != 0 {
					apply(protocol.Event{Kind: protocol.KeyUp, Key: id, ID: uint16(code), Mods: xMods(event.State)})
				}
			}
		}
	}
}

func xButton(button byte, down bool) protocol.Event {
	if button >= 4 && button <= 7 {
		if !down {
			return protocol.Event{}
		}
		p := [...]protocol.Point{{Y: 120}, {Y: -120}, {X: -120}, {X: 120}}[button-4]
		return protocol.Event{Kind: protocol.Wheel, Point: p}
	}
	if button >= 8 {
		button -= 4
	}
	kind := protocol.ButtonUp
	if down {
		kind = protocol.ButtonDown
	}
	return protocol.Event{Kind: kind, ID: uint16(button)}
}

func (d *xDesktop) injectInput(kind, detail byte, x, y int, root xproto.Window) {
	xtest.FakeInput(d.conn, kind, detail, 0, root, int16(x), int16(y), 0)
}

func (d *xDesktop) Inject(e protocol.Event) error {
	switch e.Kind {
	case protocol.Move:
		d.injectInput(xproto.MotionNotify, 0, e.X, e.Y, d.root)
	case protocol.Relative:
		d.injectInput(xproto.MotionNotify, 1, e.X, e.Y, 0)
	case protocol.ButtonDown, protocol.ButtonUp:
		if e.ID == 0 || e.ID > 251 {
			return nil
		}
		button := byte(e.ID)
		if button >= 4 {
			button += 4
		}
		kind := byte(xproto.ButtonPress)
		if e.Kind == protocol.ButtonUp {
			kind = xproto.ButtonRelease
		}
		d.injectInput(kind, button, 0, 0, 0)
	case protocol.Wheel:
		d.vertical += e.Y
		d.horizontal += e.X
		d.vertical = d.wheel(d.vertical, 4, 5)
		d.horizontal = d.wheel(d.horizontal, 7, 6)
	case protocol.KeyDown, protocol.KeyUp, protocol.KeyRepeat:
		d.injectKeyboard(e)
	}
	return nil
}

func (d *xDesktop) wheel(amount int, positive, negative byte) int {
	button := positive
	if amount < 0 {
		button = negative
	}
	ticks := amount / 120
	for i := 0; i < min(max(ticks, -ticks), 32); i++ {
		d.injectInput(xproto.ButtonPress, button, 0, 0, 0)
		d.injectInput(xproto.ButtonRelease, button, 0, 0, 0)
	}
	return amount % 120
}
