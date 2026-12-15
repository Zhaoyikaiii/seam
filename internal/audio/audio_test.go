// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"encoding/binary"
	"testing"
)

func TestPacketRoundTrip(t *testing.T) {
	pcm := make([]byte, FrameBytes)
	neg12k := int16(-12000)
	binary.LittleEndian.PutUint16(pcm[0:], uint16(12000))
	binary.LittleEndian.PutUint16(pcm[2:], uint16(neg12k))

	raw := EncodePacket(nil, Packet{Seq: 42, SampleRate: SampleRate, Channels: Channels, PCM: pcm})
	got, err := DecodePacket(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Seq != 42 || got.SampleRate != SampleRate || got.Channels != Channels || len(got.PCM) != FrameBytes {
		t.Fatalf("unexpected decoded packet: %+v", got)
	}
	if int16(binary.LittleEndian.Uint16(got.PCM[0:])) != 12000 {
		t.Fatalf("pcm sample mismatch")
	}
}

func TestMixerMergesAndClamps(t *testing.T) {
	m := NewMixer()
	a := make([]byte, FrameBytes)
	b := make([]byte, FrameBytes)
	binary.LittleEndian.PutUint16(a[0:], uint16(int16(25000)))
	binary.LittleEndian.PutUint16(b[0:], uint16(int16(20000)))
	neg1k := int16(-1000)
	binary.LittleEndian.PutUint16(a[2:], uint16(neg1k))
	binary.LittleEndian.PutUint16(b[2:], uint16(int16(2500)))

	m.Push("macbook", a)
	m.Push("linux", b)

	out := make([]byte, FrameBytes)
	if !m.Pop(out) {
		t.Fatal("expected mixed output")
	}
	if got := int16(binary.LittleEndian.Uint16(out[0:])); got != 32767 {
		t.Fatalf("expected clamped 32767, got %d", got)
	}
	if got := int16(binary.LittleEndian.Uint16(out[2:])); got != 1500 {
		t.Fatalf("expected 1500, got %d", got)
	}
	if m.Level() <= 0 {
		t.Fatalf("expected positive RMS level, got %f", m.Level())
	}
}

func TestMixerCapsJitterQueue(t *testing.T) {
	m := NewMixer()
	for i := range 12 {
		f := make([]byte, FrameBytes)
		binary.LittleEndian.PutUint16(f[0:], uint16(i+1))
		m.Push("macbook", f)
	}
	out := make([]byte, FrameBytes)
	m.Pop(out)
	// Oldest frames (1..6) should have been dropped, leaving 7..12.
	if got := binary.LittleEndian.Uint16(out[0:]); got != 7 {
		t.Fatalf("expected drop-oldest to start at frame 7, got %d", got)
	}
}
