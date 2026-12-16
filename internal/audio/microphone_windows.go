// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"strings"
	"syscall"
	"unsafe"
)

var (
	waveOutGetNumDevs = winmm.NewProc("waveOutGetNumDevs")
	waveOutGetDevCaps = winmm.NewProc("waveOutGetDevCapsW")
)

// WAVEOUTCAPSW.szPname only holds 31 characters plus the terminator.
type waveOutCaps struct {
	manufacturer, product uint16
	version               uint32
	name                  [32]uint16
	formats               uint32
	channels, reserved    uint16
	support               uint32
}

func isCableName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return name == "cable input" || strings.HasPrefix(name, "cable input (vb-audio")
}

func isCableDevice(idOrHandle uintptr) bool {
	var caps waveOutCaps
	r, _, _ := waveOutGetDevCaps.Call(idOrHandle, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps))
	return r == 0 && isCableName(syscall.UTF16ToString(caps.name[:]))
}

func cableOutput() (uintptr, bool) {
	count, _, _ := waveOutGetNumDevs.Call()
	for id := uintptr(0); id < count; id++ {
		if isCableDevice(id) {
			return id, true
		}
	}
	return 0, false
}

func CableAvailable() bool {
	_, ok := cableOutput()
	return ok
}

func (winEngine) RenderMicrophone(ctx context.Context, mixer *Mixer, ready func()) error {
	id, ok := cableOutput()
	if !ok {
		return ErrCableMissing
	}
	return renderWave(ctx, mixer, id, ready)
}
