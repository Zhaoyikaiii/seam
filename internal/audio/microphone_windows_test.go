// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"errors"
	"testing"
)

func TestMicrophoneExcludesReturnAndLoopback(t *testing.T) {
	for name, want := range map[string]bool{
		"麦克风阵列 (Intel)":                  true,
		"USB Microphone":                 true,
		"":                               false,
		"CABLE Output (VB-Audio Virtual": false,
		"VoiceMeeter Output":             false,
		"Stereo Mix (Realtek)":           false,
		"立体声混音":                          false,
	} {
		if physicalInput(name) != want {
			t.Errorf("incorrect microphone filtering for %q", name)
		}
	}
}

func TestCableNames(t *testing.T) {
	for name, expected := range map[string]bool{
		"CABLE Input (VB-Audio Virtual Ca":      true,
		"CABLE Input (VB-Audio Virtual Cable)":  true,
		"CABLE Output (VB-Audio Virtual Cable)": false,
		"CABLE-A Input (VB-Audio Cable A)":      false,
		"Speakers (Realtek Audio)":              false,
		"Headphones":                            false,
		"":                                      false,
	} {
		if isCableName(name) != expected {
			t.Errorf("unexpected VB-CABLE match for %q", name)
		}
	}
}

func TestMissingCableDoesNotOpenDefaultDevice(t *testing.T) {
	count, _, _ := waveOutGetNumDevs.Call()
	for id := uintptr(0); id < count; id++ {
		if isCableDevice(id) {
			t.Skip("VB-CABLE is installed")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := (winEngine{}).RenderMicrophone(ctx, NewMixer(), func() {
		t.Error("reported ready without VB-CABLE")
		cancel()
	})
	if !errors.Is(err, ErrCableMissing) {
		t.Fatalf("expected a missing cable error, got %v", err)
	}
}
