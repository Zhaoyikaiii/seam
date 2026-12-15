// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"image/png"
)

const maxDIBSize = maxClipboardPixels*4 + 4096

// Classic CF_DIB is bottom-up BGR with DWORD-aligned rows. Supply it
// alongside PNG for apps that only understand the native bitmap format.
func encodeDIB(src image.Image) []byte {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	stride := (3*w + 3) &^ 3
	buf := make([]byte, 40+stride*h)
	le := binary.LittleEndian
	le.PutUint32(buf, 40)
	le.PutUint32(buf[4:], uint32(w))
	le.PutUint32(buf[8:], uint32(h))
	le.PutUint16(buf[12:], 1)
	le.PutUint16(buf[14:], 24)
	le.PutUint32(buf[20:], uint32(stride*h))
	row := image.NewRGBA(image.Rect(0, 0, w, 1))
	for y := 0; y < h; y++ {
		draw.Draw(row, row.Bounds(), src, image.Pt(b.Min.X, b.Max.Y-1-y), draw.Src)
		dst := buf[40+y*stride:]
		for x := 0; x < w; x++ {
			p := row.Pix[4*x:]
			white := 255 - p[3]
			dst[3*x], dst[3*x+1], dst[3*x+2] = p[2]+white, p[1]+white, p[0]+white
		}
	}
	return buf
}

// Windows also synthesizes CF_DIB for CF_BITMAP. Handle the common
// uncompressed 24-bit and 32-bit layouts, including top-down screenshots.
func dibPNG(buf []byte) ([]byte, error) {
	if len(buf) < 40 || len(buf) > maxDIBSize {
		return nil, ErrNoText
	}
	le := binary.LittleEndian
	header := int(le.Uint32(buf))
	w, h := int(int32(le.Uint32(buf[4:]))), int(int32(le.Uint32(buf[8:])))
	topDown := h < 0
	if topDown {
		h = -h
	}
	bits := le.Uint16(buf[14:])
	compression := le.Uint32(buf[16:])
	if (header != 40 && header != 108 && header != 124) || header > len(buf) ||
		!validImageSize(w, h) || le.Uint16(buf[12:]) != 1 || (bits != 24 && bits != 32) {
		return nil, ErrNoText
	}
	offset := header
	alpha := false
	switch compression {
	case 0: // BI_RGB: high byte is reserved, often zero
	case 3: // BI_BITFIELDS
		if bits != 32 || len(buf) < 52 || le.Uint32(buf[40:]) != 0xff0000 || le.Uint32(buf[44:]) != 0xff00 || le.Uint32(buf[48:]) != 0xff {
			return nil, ErrNoText
		}
		if header == 40 {
			offset += 12
		} else {
			alpha = le.Uint32(buf[52:]) == 0xff000000
		}
	default:
		return nil, ErrNoText
	}
	colors := le.Uint32(buf[32:])
	if colors > 256 {
		return nil, ErrNoText
	}
	offset += int(colors) * 4
	step := int(bits) / 8
	stride := (step*w + 3) &^ 3
	if offset+stride*h > len(buf) {
		return nil, ErrNoText
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		sy := h - 1 - y
		if topDown {
			sy = y
		}
		row := buf[offset+sy*stride:]
		d := dst.Pix[y*dst.Stride:]
		for x := 0; x < w; x++ {
			p := row[step*x:]
			d[4*x], d[4*x+1], d[4*x+2], d[4*x+3] = p[2], p[1], p[0], 255
			if alpha {
				d[4*x+3] = p[3]
			}
		}
	}
	var out bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&out, dst); err != nil {
		return nil, err
	}
	if out.Len() > MaxClipboardPNG {
		return nil, ErrNoText
	}
	return out.Bytes(), nil
}
