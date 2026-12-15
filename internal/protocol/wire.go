// SPDX-License-Identifier: GPL-2.0-only

// Package protocol implements the Deskflow packet format and handshake.
package protocol

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

const (
	MagicBarrier = "Barrier"
	MagicSynergy = "Synergy"
	MinMinor     = 6
	MaxMinor     = 8
	MaxFrame     = 1 << 20
	MaxName      = 128
)

var (
	BE        = binary.BigEndian
	ErrPacket = errors.New("invalid Deskflow packet")
)

type Reader struct {
	input  *bufio.Reader
	buf    []byte
	header [4]byte
}

func NewReader(r io.Reader) *Reader {
	return &Reader{input: bufio.NewReaderSize(r, 16<<10), buf: make([]byte, 512)}
}

// Next returns a payload valid until the next call. The limit is checked
// before growing the buffer, including during the handshake.
func (r *Reader) Next(limit int) ([]byte, error) {
	if _, err := io.ReadFull(r.input, r.header[:]); err != nil {
		return nil, err
	}
	size := BE.Uint32(r.header[:])
	if size < 4 || size > uint32(limit) || size > MaxFrame {
		return nil, fmt.Errorf("%w: length %d", ErrPacket, size)
	}
	if int(size) > cap(r.buf) {
		r.buf = make([]byte, size)
	}
	p := r.buf[:size]
	_, err := io.ReadFull(r.input, p)
	return p, err
}

// Frame appends a length-prefixed packet.
func Frame(dst []byte, code string, body []byte) []byte {
	dst = BE.AppendUint32(dst, uint32(len(code)+len(body)))
	dst = append(dst, code...)
	return append(dst, body...)
}

type Writer struct {
	output io.Writer
	packet []byte
}

func NewWriter(w io.Writer) *Writer {
	return &Writer{output: w, packet: make([]byte, 0, 1024)}
}

func (w *Writer) Write(code string, body []byte) error {
	w.packet = Frame(w.packet[:0], code, body)
	return w.Batch(w.packet)
}

func (w *Writer) Batch(p []byte) error {
	n, err := w.output.Write(p)
	if err == nil && n != len(p) {
		return io.ErrShortWrite
	}
	return err
}

func Hello(major, minor uint16, name string) []byte {
	buf := make([]byte, 0, 8+len(name))
	buf = BE.AppendUint16(buf, major)
	buf = BE.AppendUint16(buf, minor)
	if name != "" {
		buf = BE.AppendUint32(buf, uint32(len(name)))
		buf = append(buf, name...)
	}
	return buf
}

func ParseHello(p []byte, reply bool) (magic string, minor uint16, name string, err error) {
	if len(p) < 11 || (string(p[:7]) != MagicBarrier && string(p[:7]) != MagicSynergy) {
		return "", 0, "", fmt.Errorf("%w: hello", ErrPacket)
	}
	major, minor := BE.Uint16(p[7:9]), BE.Uint16(p[9:11])
	if major != 1 || minor < MinMinor {
		return "", 0, "", fmt.Errorf("unsupported protocol %d.%d", major, minor)
	}
	if reply {
		if len(p) < 15 || len(p) > 15+MaxName || len(p) == 15 || BE.Uint32(p[11:15]) != uint32(len(p)-15) {
			return "", 0, "", fmt.Errorf("%w: hello name", ErrPacket)
		}
		name = string(p[15:])
	} else if len(p) != 11 {
		return "", 0, "", fmt.Errorf("%w: hello length", ErrPacket)
	}
	return string(p[:7]), minor, name, nil
}

// Parts separates the four-byte packet code from its body. p comes from Reader.Next.
func Parts(p []byte) (string, []byte) { return string(p[:4]), p[4:] }

func Signed(p []byte) int { return int(int16(BE.Uint16(p))) }
