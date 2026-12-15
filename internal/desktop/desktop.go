// SPDX-License-Identifier: GPL-2.0-only

// Package desktop isolates native input and clipboard APIs from the network.
package desktop

import (
	"context"
	"errors"

	"seam/internal/protocol"
)

var ErrNoText = errors.New("clipboard has no supported text")

// ErrAccessibility can be returned by Open or by an active Capture session.
var ErrAccessibility = errors.New("请在「系统设置 → 隐私与安全性 → 辅助功能」中允许 Seam，授权后服务将自动恢复")

type Decision struct {
	// Capture enables both pointer and keyboard capture (legacy combined mode).
	Capture bool
	// CapturePointer and CaptureKeyboard control pointer and keyboard capture independently.
	CapturePointer  bool
	CaptureKeyboard bool
	// CaptureSwipes requests exclusive three- and four-finger swipes
	// while both mouse and keyboard are being routed off this computer.
	CaptureSwipes bool
	// ObservePointer reports local motion and buttons even away from an edge.
	ObservePointer bool
	// Consume swallows the triggering event without altering continuous capture state
	// (used for global routing hotkeys while local).
	Consume bool
	// LeaderPending indicates a multi-key Leader sequence is in progress so the next
	// local keydown should be inspected even without modifiers.
	LeaderPending bool
	// MacShortcuts affects only physical keys used locally on a Mac.
	MacShortcuts MacShortcuts
	Warp         bool
	Point        protocol.Point
}

func (d Decision) PointerActive() bool  { return d.Capture || d.CapturePointer }
func (d Decision) KeyboardActive() bool { return d.Capture || d.CaptureKeyboard }

// PointerLocator can seed shared motion when a route changed without an edge crossing.
type PointerLocator interface {
	PointerPosition() (protocol.Point, bool)
}

type Desktop interface {
	Bounds() protocol.Rect
	Capture(context.Context, func(protocol.Event) Decision) error
	Wake()
	Inject(protocol.Event) error
	ReadClipboard() (string, error)
	WriteClipboard(string) error
	Close()
}
