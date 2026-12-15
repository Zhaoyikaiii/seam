// SPDX-License-Identifier: GPL-2.0-only

package protocol

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestInputWireFormat(t *testing.T) {
	cases := []struct {
		e       Event
		version uint16
		hex     string
	}{
		{Event{Kind: Move, Point: Point{-8, 302}}, 8, "00000008444d4d56fff8012e"},
		{Event{Kind: Enter, Point: Point{15, 32}, Seq: 3, Mods: 1}, 8, "0000000e43494e4e000f0020000000030001"},
		{Event{Kind: KeyDown, Key: 0x62, ID: 23, Mods: 2}, 6, "0000000a444b444e006200020017"},
		{Event{Kind: KeyDown, Key: 0x62, ID: 23, Mods: 2}, 8, "0000000e444b444c00620002001700000000"},
		{Event{Kind: KeyRepeat, Key: 0x62, ID: 23, Count: 4}, 8, "00000010444b5250006200000004001700000000"},
	}
	for _, tc := range cases {
		p := AppendEvent(nil, tc.e, tc.version)
		if hex.EncodeToString(p) != tc.hex {
			t.Fatalf("event %v encoded as %x", tc.e, p)
		}
		code, body := Parts(p[4:])
		event, ok, err := ParseEvent(code, body, tc.version)
		if err != nil || !ok || event != tc.e {
			t.Fatalf("decode %s: %+v %t %v", code, event, ok, err)
		}
	}
}

func TestReaderRejectsOversizeBeforeReadingBody(t *testing.T) {
	r := NewReader(bytes.NewReader([]byte{0, 0x20, 0, 0}))
	if _, err := r.Next(MaxFrame); !errors.Is(err, ErrPacket) {
		t.Fatalf("oversize: %v", err)
	}
}

func TestClipboardChunkRoundTrip(t *testing.T) {
	want := strings.Repeat("桌面📋", 6000)
	r := NewReader(bytes.NewReader(ClipboardFrames(nil, want, 23)))
	var c Clipboard
	var completed bool
	for {
		buf, err := r.Next(MaxFrame)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		code, body := Parts(buf)
		if code != "DCLP" {
			continue
		}
		value, seq, ready, err := c.Push(body)
		if err != nil || seq != 23 {
			t.Fatalf("clip: seq %d, %v", seq, err)
		}
		if ready {
			if value != want {
				t.Fatal("clipboard text changed")
			}
			completed = true
		}
	}
	if !completed {
		t.Fatal("clipboard transfer did not finish")
	}
}

func BenchmarkMouseFrameEncode(b *testing.B) {
	data := make([]byte, 0, 16)
	e := Event{Kind: Move, Point: Point{X: -73, Y: 400}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		data = AppendEvent(data[:0], e, 8)
	}
	if len(data) != 12 {
		b.Fatal("invalid frame size")
	}
}

func BenchmarkMouseFrameDecode(b *testing.B) {
	data := AppendEvent(nil, Event{Kind: Move, Point: Point{123, 456}}, 8)
	source := bytes.NewReader(bytes.Repeat(data, 1024))
	reader := NewReader(source)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%1024 == 0 {
			source.Seek(0, io.SeekStart)
		}
		p, err := reader.Next(MaxFrame)
		if err != nil {
			b.Fatal(err)
		}
		code, body := Parts(p)
		e, _, err := ParseEvent(code, body, 8)
		if err != nil || e.Y != 456 {
			b.Fatal(e, err)
		}
	}
}
