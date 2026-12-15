// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func clipboardSample(t *testing.T) ClipboardContent {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	m.SetNRGBA(0, 1, color.NRGBA{0, 0, 255, 255})
	m.SetNRGBA(2, 1, color.NRGBA{0, 255, 0, 128})
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	return ClipboardContent{PNG: b.Bytes()}
}

func TestClipboardValidation(t *testing.T) {
	c := clipboardSample(t)
	if !c.Valid() {
		t.Fatal("valid PNG rejected")
	}
	for _, bad := range []ClipboardContent{{}, {Text: "\x00"}, {Text: "both", PNG: c.PNG}, {PNG: []byte("not PNG")}, {PNG: c.PNG[:len(c.PNG)-12]}} {
		if _, err := bad.decodeImage(); err == nil {
			t.Error("invalid image accepted")
		}
	}
	if validImageSize(10000, 10000) || validImageSize(0, 1) || validImageSize(1<<30, 1) || !validImageSize(3840, 2160) {
		t.Fatal("unexpected size limits")
	}
}
