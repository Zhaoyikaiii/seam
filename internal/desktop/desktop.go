// SPDX-License-Identifier: GPL-2.0-only

// Package desktop isolates native input and clipboard APIs from the network.
package desktop

import (
	"context"
	"errors"

	"deskflow-go/internal/protocol"
)

var ErrNoText = errors.New("clipboard has no supported text")

type Decision struct {
	// Capture enables both pointer and keyboard capture (legacy combined mode).
	Capture bool
	// CapturePointer and CaptureKeyboard control pointer and keyboard capture independently.
	CapturePointer  bool
	CaptureKeyboard bool
	// Consume swallows the triggering event without altering continuous capture state
	// (used for global routing hotkeys while local).
	Consume bool
	// LeaderPending indicates a multi-key Leader sequence is in progress so the next
	// local keydown should be inspected even without modifiers.
	LeaderPending bool
	Warp          bool
	Point         protocol.Point
}

func (d Decision) PointerActive() bool  { return d.Capture || d.CapturePointer }
func (d Decision) KeyboardActive() bool { return d.Capture || d.CaptureKeyboard }

type Desktop interface {
	Bounds() protocol.Rect
	Capture(context.Context, func(protocol.Event) Decision) error
	Wake()
	Inject(protocol.Event) error
	ReadClipboard() (string, error)
	WriteClipboard(string) error
	Close()
}
