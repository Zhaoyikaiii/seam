// SPDX-License-Identifier: GPL-2.0-only

package protocol

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const MaxText = 64 << 10
const ClipboardLimit = MaxText + 12
const clipboardChunk = 8192

func ClipboardFrames(dst []byte, text string, seq uint32) []byte {
	if !ValidText(text) {
		return dst
	}
	var b [10 + clipboardChunk]byte
	// CCLP declares ownership. DCLP carries the marshalled clipboard.
	BE.PutUint32(b[1:], seq)
	dst = Frame(dst, "CCLP", b[:5])
	size := strconv.AppendInt(b[10:10], int64(12+len(text)), 10)
	dst = appendChunk(dst, b[:], 1, len(size))
	BE.PutUint32(b[10:], 1)
	BE.PutUint32(b[14:], 0) // plain text format
	BE.PutUint32(b[18:], uint32(len(text)))
	n := copy(b[22:10+clipboardChunk], text)
	dst = appendChunk(dst, b[:], 2, 12+n)
	for text = text[n:]; len(text) > 0; text = text[n:] {
		n = copy(b[10:10+clipboardChunk], text)
		dst = appendChunk(dst, b[:], 2, n)
	}
	return appendChunk(dst, b[:], 3, 0)
}

func appendChunk(dst, body []byte, marker byte, n int) []byte {
	body[5] = marker
	BE.PutUint32(body[6:], uint32(n))
	return Frame(dst, "DCLP", body[:10+n])
}

func ValidText(text string) bool {
	return len(text) <= MaxText && utf8.ValidString(text) && strings.IndexByte(text, 0) == -1
}

type Clipboard struct {
	active, drop bool
	expected     int
	id           byte
	seq          uint32
	data         []byte
}

func (c *Clipboard) Push(b []byte) (text string, seq uint32, ready bool, err error) {
	if len(b) < 10 || b[0] > 1 || BE.Uint32(b[6:]) != uint32(len(b)-10) {
		return "", 0, false, fmt.Errorf("%w: clipboard header", ErrPacket)
	}
	id, seq, mark, data := b[0], BE.Uint32(b[1:]), b[5], b[10:]
	if mark == 1 {
		n, err := strconv.ParseUint(string(data), 10, 64)
		if err != nil {
			return "", 0, false, fmt.Errorf("%w: clipboard size", ErrPacket)
		}
		c.active, c.id, c.seq, c.drop = true, id, seq, n > ClipboardLimit || id != 0
		c.data = c.data[:0]
		if !c.drop {
			c.expected = int(n)
		}
		return "", seq, false, nil
	}
	if !c.active || c.id != id || c.seq != seq || (mark != 2 && mark != 3) {
		return "", 0, false, fmt.Errorf("%w: clipboard sequence", ErrPacket)
	}
	if mark == 3 {
		c.active = false
	}
	if c.drop {
		return "", seq, false, nil
	}
	if mark == 2 && len(data) <= c.expected-len(c.data) {
		c.data = append(c.data, data...)
		return "", seq, false, nil
	}
	if mark == 3 && len(data) == 0 && len(c.data) == c.expected {
		text, ready, err := clipboardText(c.data)
		return text, seq, ready, err
	}
	return "", 0, false, fmt.Errorf("%w: clipboard length", ErrPacket)
}

func clipboardText(data []byte) (string, bool, error) {
	bad := fmt.Errorf("%w: clipboard format", ErrPacket)
	if len(data) < 4 {
		return "", false, bad
	}
	formats := BE.Uint32(data)
	data = data[4:]
	var text string
	var ready bool
	for i := uint32(0); i < formats; i++ {
		if len(data) < 8 || BE.Uint32(data[4:]) > uint32(len(data)-8) {
			return "", false, bad
		}
		format, n := BE.Uint32(data), BE.Uint32(data[4:])
		data = data[8:]
		if format == 0 {
			text = strings.ReplaceAll(string(data[:n]), "\r\n", "\n")
			ready = ValidText(text)
		}
		data = data[n:]
	}
	if len(data) != 0 {
		return "", false, bad
	}
	return text, ready, nil
}
