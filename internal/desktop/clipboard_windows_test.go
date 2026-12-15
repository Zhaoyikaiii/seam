// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"encoding/binary"
	"image/color"
	"testing"
)

func TestWindowsDIB(t *testing.T) {
	sample, err := clipboardSample(t).decodeImage()
	if err != nil {
		t.Fatal(err)
	}
	dib := encodeDIB(sample)
	if len(dib) != 64 || dib[40] != 255 || dib[54] != 255 {
		t.Fatal("invalid bottom-up, padded BGR")
	}
	png, err := dibPNG(dib)
	if err != nil {
		t.Fatal(err)
	}
	img, err := (ClipboardContent{PNG: png}).decodeImage()
	if err != nil {
		t.Fatal(err)
	}
	if color.NRGBAModel.Convert(img.At(0, 0)) != (color.NRGBA{255, 0, 0, 255}) ||
		color.NRGBAModel.Convert(img.At(2, 1)) != (color.NRGBA{127, 255, 127, 255}) {
		t.Fatal("wrong orientation, channel order or alpha")
	}
	for i := 0; i < len(dib); i++ {
		if _, err := dibPNG(dib[:i]); err == nil {
			t.Fatalf("accepted %d-byte bitmap", i)
		}
	}
	le := binary.LittleEndian
	le.PutUint16(dib[14:], 32)
	le.PutUint32(dib[8:], 0xfffffffe) // negative height, top-down
	png, err = dibPNG(dib)
	if err != nil {
		t.Fatal(err)
	}
	img, err = (ClipboardContent{PNG: png}).decodeImage()
	if err != nil || color.NRGBAModel.Convert(img.At(0, 0)) != (color.NRGBA{0, 0, 255, 255}) {
		t.Fatal("bad top-down BGRX")
	}
	le.PutUint32(dib[4:], 1<<30)
	if _, err := dibPNG(dib); err == nil {
		t.Fatal("oversize bitmap")
	}
}
