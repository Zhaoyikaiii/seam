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
	Capture bool
	Warp    bool
	Point   protocol.Point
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
