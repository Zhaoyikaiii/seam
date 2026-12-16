// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	waveInGetNumDevs      = winmm.NewProc("waveInGetNumDevs")
	waveInGetDevCaps      = winmm.NewProc("waveInGetDevCapsW")
	waveInMessage         = winmm.NewProc("waveInMessage")
	waveInOpen            = winmm.NewProc("waveInOpen")
	waveInPrepareHeader   = winmm.NewProc("waveInPrepareHeader")
	waveInUnprepareHeader = winmm.NewProc("waveInUnprepareHeader")
	waveInAddBuffer       = winmm.NewProc("waveInAddBuffer")
	waveInStart           = winmm.NewProc("waveInStart")
	waveInReset           = winmm.NewProc("waveInReset")
	waveInClose           = winmm.NewProc("waveInClose")
)

func physicalInput(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, virtual := range []string{"cable output", "vb-audio", "virtual cable", "voicemeeter", "stereo mix", "立体声混音", "loopback", "blackhole"} {
		if strings.Contains(lower, virtual) {
			return false
		}
	}
	return lower != ""
}

func waveDeviceName(id uintptr) string {
	// WAVEINCAPSW is WAVEOUTCAPSW without the final support field.
	var caps waveOutCaps
	r, _, _ := waveInGetDevCaps.Call(id, uintptr(unsafe.Pointer(&caps)), unsafe.Offsetof(caps.support))
	name := syscall.UTF16ToString(caps.name[:])
	if r != 0 {
		return ""
	}
	return name
}

func microphoneInput() (uintptr, string) {
	count, _, _ := waveInGetNumDevs.Call()
	var preferred, flags uint32
	const preferredGet = 0x2000 + 21 // DRVM_MAPPER_PREFERRED_GET
	if r, _, _ := waveInMessage.Call(^uintptr(0), preferredGet, uintptr(unsafe.Pointer(&preferred)), uintptr(unsafe.Pointer(&flags))); r == 0 && uintptr(preferred) < count {
		if name := waveDeviceName(uintptr(preferred)); physicalInput(name) {
			return uintptr(preferred), name
		}
	}
	// CABLE Output may already be set as Windows' default recording device.
	for id := uintptr(0); id < count; id++ {
		if name := waveDeviceName(id); physicalInput(name) {
			return id, name
		}
	}
	return 0, ""
}

func (winEngine) MicrophoneDevices() MicrophoneDevices {
	_, name := microphoneInput()
	d := MicrophoneDevices{Input: name}
	if CableAvailable() {
		count, _, _ := waveInGetNumDevs.Call()
		for id := uintptr(0); id < count; id++ {
			if strings.HasPrefix(strings.ToLower(waveDeviceName(id)), "cable output (vb-audio") {
				d.Output = "CABLE Output"
				break
			}
		}
	}
	return d
}

func (winEngine) CaptureMicrophone(ctx context.Context, input string, onFrame func([]byte)) error {
	id, name := microphoneInput()
	if name == "" || name != input {
		return ErrMicMissing
	}
	format := waveFormatEx{FormatTag: 1, Channels: 1, SamplesPerSec: SampleRate, AvgBytesPerSec: SampleRate * 2, BlockAlign: 2, BitsPerSample: 16}
	var handle uintptr
	if r, _, _ := waveInOpen.Call(uintptr(unsafe.Pointer(&handle)), id, uintptr(unsafe.Pointer(&format)), 0, 0, 0); r != 0 {
		return fmt.Errorf("waveInOpen (%d)", r)
	}
	defer waveInClose.Call(handle)
	if waveDeviceName(handle) != input {
		return ErrMicMissing
	}
	const size = 6
	var data [size][MicFrameBytes]byte
	var hdr [size]waveHdr
	var pin runtime.Pinner
	pin.Pin(&data)
	pin.Pin(&hdr)
	defer pin.Unpin()
	prepared := 0
	defer func() {
		waveInReset.Call(handle)
		for i := range prepared {
			waveInUnprepareHeader.Call(handle, uintptr(unsafe.Pointer(&hdr[i])), unsafe.Sizeof(hdr[i]))
		}
	}()
	enqueue := func(i int) error {
		hdr[i].BytesRecorded = 0
		if r, _, _ := waveInAddBuffer.Call(handle, uintptr(unsafe.Pointer(&hdr[i])), unsafe.Sizeof(hdr[i])); r != 0 {
			return fmt.Errorf("waveInAddBuffer (%d)", r)
		}
		return nil
	}
	for i := range size {
		hdr[i] = waveHdr{Data: uintptr(unsafe.Pointer(&data[i][0])), BufferLength: MicFrameBytes}
		if r, _, _ := waveInPrepareHeader.Call(handle, uintptr(unsafe.Pointer(&hdr[i])), unsafe.Sizeof(hdr[i])); r != 0 {
			return fmt.Errorf("waveInPrepareHeader (%d)", r)
		}
		prepared++
		if err := enqueue(i); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return nil
	}
	if r, _, _ := waveInStart.Call(handle); r != 0 {
		return fmt.Errorf("waveInStart (%d)", r)
	}
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	last := time.Now()
	i := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			if now.Sub(last) > 3*time.Second {
				return ErrMicMissing
			}
			for range size {
				if atomic.LoadUint32(&hdr[i].Flags)&1 == 0 {
					break
				} // WHDR_DONE
				if hdr[i].BytesRecorded == MicFrameBytes {
					onFrame(data[i][:])
					last = now
				}
				if err := enqueue(i); err != nil {
					return err
				}
				i = (i + 1) % size
			}
		}
	}
}
