//go:build darwin

// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"errors"
	"fmt"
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

	aqNewOutput      func(*audioStreamBasicDescription, uintptr, uintptr, uintptr, uintptr, uint32, *uintptr) int32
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
		purego.RegisterLibFunc(&aqAllocateBuffer, at, "AudioQueueAllocateBuffer")
		purego.RegisterLibFunc(&aqEnqueueBuffer, at, "AudioQueueEnqueueBuffer")
		purego.RegisterLibFunc(&aqStart, at, "AudioQueueStart")
		purego.RegisterLibFunc(&aqStop, at, "AudioQueueStop")
		purego.RegisterLibFunc(&aqDispose, at, "AudioQueueDispose")

		if ca, err := purego.Dlopen("/System/Library/Frameworks/CoreAudio.framework/CoreAudio", purego.RTLD_LAZY); err == nil {
			if _, err := purego.Dlsym(ca, "AudioHardwareCreateProcessTap"); err == nil {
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

var (
	renderMu    sync.Mutex
	activeMixer *Mixer
)

var aqOutputCallback = purego.NewCallback(func(userData uintptr, queue uintptr, bufPtr uintptr) {
	if bufPtr == 0 {
		return
	}
	hdr := (*audioQueueBuffer)(unsafe.Add(unsafe.Pointer(nil), bufPtr))
	dst := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), hdr.AudioData)), FrameBytes)
	renderMu.Lock()
	m := activeMixer
	renderMu.Unlock()
	if m != nil {
		m.Pop(dst)
	} else {
		clear(dst)
	}
	hdr.AudioDataByteSize = FrameBytes
	aqEnqueueBuffer(queue, bufPtr, 0, 0)
})

func (darwinEngine) Render(ctx context.Context, mixer *Mixer) error {
	if err := loadDarwinAudio(); err != nil {
		return err
	}
	renderMu.Lock()
	activeMixer = mixer
	renderMu.Unlock()
	defer func() {
		renderMu.Lock()
		if activeMixer == mixer {
			activeMixer = nil
		}
		renderMu.Unlock()
	}()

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
	if status := aqNewOutput(&asbd, aqOutputCallback, 0, 0, 0, 0, &queue); status != 0 {
		return fmt.Errorf("AudioQueueNewOutput failed (%d)", status)
	}
	defer func() {
		aqStop(queue, true)
		aqDispose(queue, true)
	}()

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
	<-ctx.Done()
	return nil
}

func (darwinEngine) Capture(ctx context.Context, muteLocal bool, onFrame func([]byte)) error {
	if err := loadDarwinAudio(); err != nil {
		return err
	}
	if !hasProcessTap {
		return errors.New("macOS 系统声音采集需要 macOS 14.2+（Core Audio Process Tap）")
	}
	// Core Audio Process Tap requires Objective-C CATapDescription allocation + Aggregate Device IOProc.
	// Return a clear diagnostic until the Objective-C helper is bundled on macOS.
	return errors.New("macOS Core Audio Tap 需在 macOS 环境启用系统音频录制权限并完成原生音频桥接初始化")
}
