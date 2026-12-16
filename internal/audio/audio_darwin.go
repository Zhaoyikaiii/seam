//go:build darwin

// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

type audioStreamBasicDescription struct {
	SampleRate       float64
	FormatID         uint32
	FormatFlags      uint32
	BytesPerPacket   uint32
	FramesPerPacket  uint32
	BytesPerFrame    uint32
	ChannelsPerFrame uint32
	BitsPerChannel   uint32
	Reserved         uint32
}

type audioQueueBuffer struct {
	AudioDataBytesCapacity uint32
	AudioData              uintptr
	AudioDataByteSize      uint32
	UserData               uintptr
	PacketDescCapacity     uint32
	PacketDescs            uintptr
	PacketDescCount        uint32
}

var (
	darwinAudioOnce sync.Once
	darwinAudioErr  error
	hasProcessTap   bool

	aqNewOutput      func(*audioStreamBasicDescription, uintptr, *Mixer, uintptr, uintptr, uint32, *uintptr) int32
	aqNewInput       func(*audioStreamBasicDescription, uintptr, *micInput, uintptr, uintptr, uint32, *uintptr) int32
	aqAllocateBuffer func(uintptr, uint32, *uintptr) int32
	aqEnqueueBuffer  func(uintptr, uintptr, uint32, uintptr) int32
	aqStart          func(uintptr, uintptr) int32
	aqStop           func(uintptr, bool) int32
	aqDispose        func(uintptr, bool) int32
)

func loadDarwinAudio() error {
	darwinAudioOnce.Do(func() {
		at, err := purego.Dlopen("/System/Library/Frameworks/AudioToolbox.framework/AudioToolbox", purego.RTLD_LAZY)
		if err != nil {
			darwinAudioErr = fmt.Errorf("load AudioToolbox: %w", err)
			return
		}
		purego.RegisterLibFunc(&aqNewOutput, at, "AudioQueueNewOutput")
		purego.RegisterLibFunc(&aqSetDevice, at, "AudioQueueSetProperty")
		purego.RegisterLibFunc(&aqNewInput, at, "AudioQueueNewInput")
		purego.RegisterLibFunc(&aqAllocateBuffer, at, "AudioQueueAllocateBuffer")
		purego.RegisterLibFunc(&aqEnqueueBuffer, at, "AudioQueueEnqueueBuffer")
		purego.RegisterLibFunc(&aqStart, at, "AudioQueueStart")
		purego.RegisterLibFunc(&aqStop, at, "AudioQueueStop")
		purego.RegisterLibFunc(&aqDispose, at, "AudioQueueDispose")

		if ca, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_LAZY); err == nil {
			bindDevices(ca)
			if _, err := purego.Dlsym(ca, "AudioHardwareCreateProcessTap"); err == nil {
				bindTap(ca)
				hasProcessTap = true
			}
		}
	})
	return darwinAudioErr
}

type darwinEngine struct{}

func NewEngine() Engine { return darwinEngine{} }

func Probe() Capabilities {
	err := loadDarwinAudio()
	if err != nil {
		return Capabilities{Note: err.Error()}
	}
	note := "macOS AudioQueue 播放"
	if hasProcessTap {
		note = "macOS CoreAudio Tap 采集 + AudioQueue 播放"
	} else {
		note = "macOS 播放可用（系统声音采集需 macOS 14.2+ 或虚拟音频输入）"
	}
	return Capabilities{
		Capture: hasProcessTap,
		Render:  true,
		Note:    note,
	}
}

var aqOutputCallback = purego.NewCallback(func(m *Mixer, queue uintptr, bufPtr uintptr) {
	if bufPtr == 0 {
		return
	}
	hdr := (*audioQueueBuffer)(unsafe.Add(unsafe.Pointer(nil), bufPtr))
	dst := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), hdr.AudioData)), FrameBytes)
	m.Pop(dst)
	hdr.AudioDataByteSize = FrameBytes
	aqEnqueueBuffer(queue, bufPtr, 0, 0)
})

func (darwinEngine) Render(ctx context.Context, mixer *Mixer) error {
	return renderQueue(ctx, mixer, "", nil)
}

func renderQueue(ctx context.Context, mixer *Mixer, uid string, ready func()) error {
	if err := loadDarwinAudio(); err != nil {
		return err
	}
	var pin runtime.Pinner
	pin.Pin(mixer)
	defer pin.Unpin()
	asbd := audioStreamBasicDescription{
		SampleRate:       SampleRate,
		FormatID:         0x6c70636d, // 'lpcm'
		FormatFlags:      12,         // kAudioFormatFlagIsSignedInteger | kAudioFormatFlagIsPacked
		BytesPerPacket:   Channels * 2,
		FramesPerPacket:  1,
		BytesPerFrame:    Channels * 2,
		ChannelsPerFrame: Channels,
		BitsPerChannel:   16,
	}
	var queue uintptr
	if status := aqNewOutput(&asbd, aqOutputCallback, mixer, 0, 0, 0, &queue); status != 0 {
		return fmt.Errorf("AudioQueueNewOutput failed (%d)", status)
	}
	defer func() {
		aqStop(queue, true)
		aqDispose(queue, true)
	}()

	if uid != "" {
		if err := setQueueDevice(queue, uid); err != nil {
			return err
		}
	}
	const numBufs = 4
	for range numBufs {
		var bufPtr uintptr
		if status := aqAllocateBuffer(queue, FrameBytes, &bufPtr); status != 0 {
			return fmt.Errorf("AudioQueueAllocateBuffer failed (%d)", status)
		}
		hdr := (*audioQueueBuffer)(unsafe.Add(unsafe.Pointer(nil), bufPtr))
		dst := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), hdr.AudioData)), FrameBytes)
		clear(dst)
		hdr.AudioDataByteSize = FrameBytes
		aqEnqueueBuffer(queue, bufPtr, 0, 0)
	}

	if status := aqStart(queue, 0); status != 0 {
		return fmt.Errorf("AudioQueueStart failed (%d)", status)
	}
	if ready != nil {
		ready()
	}
	<-ctx.Done()
	return nil
}
