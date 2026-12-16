// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var loadAVFoundation = sync.OnceValue(func() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/AVFoundation.framework/AVFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	return err
})

func microphonePermission(ctx context.Context) error {
	if err := loadAVFoundation(); err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sel := objc.RegisterName
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	// macOS can terminate an executable that asks without a usage description.
	bundle := objc.ID(objc.GetClass("NSBundle")).Send(sel("mainBundle"))
	if bundle.Send(sel("objectForInfoDictionaryKey:"), ns("NSMicrophoneUsageDescription")) == 0 {
		return fmt.Errorf("missing NSMicrophoneUsageDescription in Seam.app")
	}
	device := objc.ID(objc.GetClass("AVCaptureDevice"))
	media := ns("soun") // AVMediaTypeAudio
	switch device.Send(sel("authorizationStatusForMediaType:"), media) {
	case 3: // AVAuthorizationStatusAuthorized
		return nil
	case 0: // AVAuthorizationStatusNotDetermined
		result := make(chan bool, 1)
		block := objc.NewBlock(func(_ objc.Block, granted bool) { result <- granted })
		defer block.Release()
		device.Send(sel("requestAccessForMediaType:completionHandler:"), media, block)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case granted := <-result:
			if granted {
				return nil
			}
		}
	}
	return ErrMicPermission
}

type micInput struct {
	frames chan [MicFrameBytes]byte
	offset int
	frame  [MicFrameBytes]byte
}

// Never wait on the network or the node lock on the AudioQueue thread.
// AudioQueue can deliver short buffers, so retain partial frames.
var micCallback = purego.NewCallback(func(s *micInput, queue uintptr, b *audioQueueBuffer, _ uintptr, _ uint32, _ uintptr) {
	if b.AudioData != 0 && b.AudioDataByteSize <= b.AudioDataBytesCapacity {
		data := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), b.AudioData)), b.AudioDataByteSize)
		for len(data) != 0 {
			n := copy(s.frame[s.offset:], data)
			data = data[n:]
			s.offset += n
			if s.offset == len(s.frame) {
				select {
				case s.frames <- s.frame:
				default:
				}
				s.offset = 0
			}
		}
	}
	aqEnqueueBuffer(queue, uintptr(unsafe.Pointer(b)), 0, 0)
})

func (darwinEngine) CaptureMicrophone(ctx context.Context, input string, onFrame func([]byte)) error {
	if err := loadDarwinAudio(); err != nil {
		return err
	}
	devices, uid := macDevices()
	if input == "" || devices.Input != input {
		return ErrMicMissing
	}
	if err := microphonePermission(ctx); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return nil
	}
	// Ask AudioQueue to convert the selected input to mono linear PCM.
	format := audioStreamBasicDescription{
		SampleRate: SampleRate, FormatID: 0x6c70636d, FormatFlags: 12,
		BytesPerPacket: 2, FramesPerPacket: 1, BytesPerFrame: 2,
		ChannelsPerFrame: 1, BitsPerChannel: 16,
	}
	s := &micInput{frames: make(chan [MicFrameBytes]byte, 4)}
	var pin runtime.Pinner
	pin.Pin(s)
	defer pin.Unpin()
	var queue uintptr
	if code := aqNewInput(&format, micCallback, s, 0, 0, 0, &queue); code != 0 {
		return fmt.Errorf("AudioQueueNewInput (%d)", code)
	}
	defer aqDispose(queue, true)
	if err := setQueueDevice(queue, uid); err != nil {
		return err
	}
	for range 4 {
		var b uintptr
		if code := aqAllocateBuffer(queue, MicFrameBytes, &b); code != 0 {
			return fmt.Errorf("AudioQueueAllocateBuffer (%d)", code)
		}
		if code := aqEnqueueBuffer(queue, b, 0, 0); code != 0 {
			return fmt.Errorf("AudioQueueEnqueueBuffer (%d)", code)
		}
	}
	if code := aqStart(queue, 0); code != 0 {
		return fmt.Errorf("AudioQueueStart (%d)", code)
	}
	defer aqStop(queue, true)
	timeout := time.NewTimer(3 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timeout.C:
			return fmt.Errorf("no microphone buffers from AudioQueue")
		case frame := <-s.frames:
			timeout.Reset(3 * time.Second)
			onFrame(frame[:])
		}
	}
}
