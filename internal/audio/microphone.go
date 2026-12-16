// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"errors"
)

// Microphone audio is a separate, fixed-format stream. Each frame is 10 ms
// of mono 48 kHz signed 16-bit little-endian PCM, with no system audio.
const MicFrameBytes = FrameSamples * 2

var (
	ErrMicPermission = errors.New("microphone access denied")
	ErrCableMissing  = errors.New("virtual microphone output not found")
	ErrMicMissing    = errors.New("microphone input unavailable")
)

// Inventory never opens a recording stream or prompts for access. Only
// advertise names, not native device handles, addresses or hardware IDs.
type MicrophoneDevices struct {
	Input  string `json:"input"`
	Output string `json:"output"`
}

type MicrophoneProbe interface {
	MicrophoneDevices() MicrophoneDevices
}

type MicrophoneSource interface {
	CaptureMicrophone(ctx context.Context, input string, onFrame func([]byte)) error
}

// A sink must never fall back to the system speakers.
type MicrophoneSink interface {
	RenderMicrophone(ctx context.Context, mixer *Mixer, ready func()) error
}

// The virtual cable takes stereo PCM. Copy mono to both channels so apps
// reading either channel get the full signal.
func (m *Mixer) PushMicrophone(pcm []byte) {
	if len(pcm) != MicFrameBytes {
		return
	}
	var stereo [FrameBytes]byte
	for i := 0; i < len(pcm); i += 2 {
		j := 2 * i
		stereo[j], stereo[j+1] = pcm[i], pcm[i+1]
		stereo[j+2], stereo[j+3] = pcm[i], pcm[i+1]
	}
	m.Push("mic", stereo[:])
}
