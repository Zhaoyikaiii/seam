// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/png"

	"seam/internal/protocol"
)

const (
	MaxClipboardPNG    = 32 << 20
	maxClipboardPixels = 32 << 20
)

var ErrClipboardChanged = errors.New("clipboard changed during transfer")

// SharedClipboard is optional. Version changes on every local copy, even
// when the same item is copied again. A write returns its own version so
// the watcher can distinguish remote updates from new local copies.
type SharedClipboard interface {
	ClipboardVersion() uint64
	ReadContent() (ClipboardContent, error)
	WriteContent(ClipboardContent, uint64) (uint64, error)
}

type ClipboardContent struct {
	Text string
	PNG  []byte
}

func (c ClipboardContent) Valid() bool {
	if c.PNG == nil {
		return len(c.Text) > 0 && protocol.ValidText(c.Text)
	}
	if c.Text != "" || len(c.PNG) == 0 || len(c.PNG) > MaxClipboardPNG {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(c.PNG))
	return err == nil && validImageSize(cfg.Width, cfg.Height)
}

func validImageSize(w, h int) bool {
	return w > 0 && h > 0 && w <= 32768 && h <= 32768 && w <= maxClipboardPixels/h
}

// Check dimensions before decoding and validate the entire PNG before
// handing it to native pasteboard clients.
func (c ClipboardContent) decodeImage() (image.Image, error) {
	if len(c.PNG) == 0 || !c.Valid() {
		return nil, ErrNoText
	}
	return png.Decode(bytes.NewReader(c.PNG))
}
