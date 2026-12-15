// SPDX-License-Identifier: GPL-2.0-only

// Package audio provides low-latency LAN PCM audio capture, mixing, and playback.
package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"sync"
)

const (
	SampleRate   = 48000
	Channels     = 2
	FrameSamples = 480 // 10ms @ 48kHz
	FrameBytes   = FrameSamples * Channels * 2
	MaxSources   = 8
	maxQueueLen  = 6 // 60ms jitter cap per source
)

var (
	ErrInvalidPacket = errors.New("invalid audio packet")
	ErrUnsupported   = errors.New("audio backend unavailable on this platform")
)

type Capabilities struct {
	Capture bool   `json:"capture"`
	Render  bool   `json:"render"`
	Note    string `json:"note"`
}

type Packet struct {
	Seq        uint32
	SampleRate uint32
	Channels   uint8
	PCM        []byte
}

func EncodePacket(dst []byte, p Packet) []byte {
	dst = binary.BigEndian.AppendUint32(dst, p.Seq)
	dst = binary.BigEndian.AppendUint32(dst, p.SampleRate)
	dst = append(dst, p.Channels)
	return append(dst, p.PCM...)
}

func DecodePacket(raw []byte) (Packet, error) {
	if len(raw) < 9 || (len(raw)-9)%2 != 0 {
		return Packet{}, ErrInvalidPacket
	}
	ch := raw[8]
	if ch == 0 || ch > 2 {
		return Packet{}, ErrInvalidPacket
	}
	sr := binary.BigEndian.Uint32(raw[4:8])
	if sr < 8000 || sr > 192000 {
		return Packet{}, ErrInvalidPacket
	}
	return Packet{
		Seq:        binary.BigEndian.Uint32(raw[0:4]),
		SampleRate: sr,
		Channels:   ch,
		PCM:        raw[9:],
	}, nil
}

// RMSLevel computes a normalized [0, 1] amplitude level for s16le PCM.
func RMSLevel(pcm []byte) float32 {
	samples := len(pcm) / 2
	if samples == 0 {
		return 0
	}
	var sum float64
	for i := 0; i+1 < len(pcm); i += 2 {
		s := float64(int16(binary.LittleEndian.Uint16(pcm[i:]))) / 32768.0
		sum += s * s
	}
	rms := math.Sqrt(sum / float64(samples))
	// Apply gentle perceptual curve so normal listening volumes look lively.
	level := math.Pow(rms, 0.55)
	if level > 1 {
		level = 1
	}
	return float32(level)
}

type sourceQueue struct {
	frames [][]byte
}

// Mixer merges PCM frames from multiple remote devices into a single 48kHz stereo stream.
type Mixer struct {
	mu      sync.Mutex
	sources map[string]*sourceQueue
	level   float32
}

func NewMixer() *Mixer {
	return &Mixer{sources: make(map[string]*sourceQueue)}
}

// Push enqueues a 10ms stereo s16le PCM frame for a named source device.
// If the source queue exceeds maxQueueLen, the oldest frame is dropped to keep latency bounded.
func (m *Mixer) Push(source string, pcm []byte) {
	if len(pcm) == 0 {
		return
	}
	buf := make([]byte, len(pcm))
	copy(buf, pcm)

	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.sources[source]
	if q == nil {
		if len(m.sources) >= MaxSources {
			return
		}
		q = &sourceQueue{}
		m.sources[source] = q
	}
	if len(q.frames) >= maxQueueLen {
		copy(q.frames, q.frames[1:])
		q.frames[len(q.frames)-1] = buf
		return
	}
	q.frames = append(q.frames, buf)
}

func (m *Mixer) Remove(source string) {
	m.mu.Lock()
	delete(m.sources, source)
	m.mu.Unlock()
}

func (m *Mixer) Clear() {
	m.mu.Lock()
	clear(m.sources)
	m.level = 0
	m.mu.Unlock()
}

func (m *Mixer) Level() float32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.level
}

// Pop writes one mixed FrameBytes frame into dst and reports whether any audio was mixed.
func (m *Mixer) Pop(dst []byte) bool {
	if len(dst) < FrameBytes {
		return false
	}
	m.mu.Lock()
	var active [][]byte
	for name, q := range m.sources {
		if len(q.frames) == 0 {
			delete(m.sources, name)
			continue
		}
		active = append(active, q.frames[0])
		q.frames = q.frames[1:]
		if len(q.frames) == 0 {
			delete(m.sources, name)
		}
	}
	m.mu.Unlock()

	if len(active) == 0 {
		clear(dst[:FrameBytes])
		m.mu.Lock()
		m.level *= 0.8
		m.mu.Unlock()
		return false
	}

	if len(active) == 1 && len(active[0]) == FrameBytes {
		copy(dst[:FrameBytes], active[0])
	} else {
		for off := 0; off+1 < FrameBytes; off += 2 {
			var acc int32
			for _, f := range active {
				if off+1 < len(f) {
					acc += int32(int16(binary.LittleEndian.Uint16(f[off:])))
				}
			}
			if acc > 32767 {
				acc = 32767
			} else if acc < -32768 {
				acc = -32768
			}
			binary.LittleEndian.PutUint16(dst[off:], uint16(int16(acc)))
		}
	}

	lvl := RMSLevel(dst[:FrameBytes])
	m.mu.Lock()
	m.level = lvl
	m.mu.Unlock()
	return true
}

// CaptureFunc streams 10ms 48kHz stereo s16le frames until ctx is canceled.
type Engine interface {
	Capture(ctx context.Context, muteLocal bool, onFrame func([]byte)) error
	Render(ctx context.Context, mixer *Mixer) error
}
