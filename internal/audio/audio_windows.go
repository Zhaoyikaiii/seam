//go:build windows

// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

var (
	winmm                  = syscall.NewLazyDLL("winmm.dll")
	waveOutOpen            = winmm.NewProc("waveOutOpen")
	waveOutClose           = winmm.NewProc("waveOutClose")
	waveOutReset           = winmm.NewProc("waveOutReset")
	waveOutPrepareHeader   = winmm.NewProc("waveOutPrepareHeader")
	waveOutUnprepareHeader = winmm.NewProc("waveOutUnprepareHeader")
	waveOutWrite           = winmm.NewProc("waveOutWrite")

	ole32            = syscall.NewLazyDLL("ole32.dll")
	coInitializeEx   = ole32.NewProc("CoInitializeEx")
	coUninitialize   = ole32.NewProc("CoUninitialize")
	coCreateInstance = ole32.NewProc("CoCreateInstance")
	coTaskMemFree    = ole32.NewProc("CoTaskMemFree")
)

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	Size           uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidMMDeviceEnumerator = guid{0xbcde0395, 0xe52f, 0x467c, [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidIMMDeviceEnumerator  = guid{0xa95664d2, 0x9614, 0x4f35, [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidIAudioClient         = guid{0x1cb9ad4c, 0xdbfa, 0x4c32, [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	iidIAudioCaptureClient  = guid{0xc8adbd64, 0xe71e, 0x48a0, [8]byte{0xa4, 0xde, 0x18, 0x5c, 0x39, 0x5c, 0xd3, 0x17}}
)

type comObj struct {
	vtbl *uintptr
}

func (o *comObj) method(index uintptr) uintptr {
	return *(*uintptr)(unsafe.Add(unsafe.Pointer(o.vtbl), index*unsafe.Sizeof(uintptr(0))))
}

func (o *comObj) release() {
	if o != nil {
		syscall.SyscallN(o.method(2), uintptr(unsafe.Pointer(o)))
	}
}

type winEngine struct{}

func NewEngine() Engine { return winEngine{} }

func Probe() Capabilities {
	return Capabilities{
		Capture: true,
		Render:  true,
		Note:    "Windows WASAPI 环回采集 + 系统混音播放",
	}
}

// Render plays mixed 48kHz stereo s16le frames via Windows waveOut (mixes cleanly with local Windows audio).
func (winEngine) Render(ctx context.Context, mixer *Mixer) error {
	return renderWave(ctx, mixer, ^uintptr(0), nil) // WAVE_MAPPER
}

func renderWave(ctx context.Context, mixer *Mixer, device uintptr, cableReady func()) (err error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	wfx := waveFormatEx{
		FormatTag:      1, // WAVE_FORMAT_PCM
		Channels:       Channels,
		SamplesPerSec:  SampleRate,
		BitsPerSample:  16,
		BlockAlign:     Channels * 2,
		AvgBytesPerSec: SampleRate * Channels * 2,
	}
	var handle uintptr
	ret, _, _ := waveOutOpen.Call(
		uintptr(unsafe.Pointer(&handle)),
		device,
		uintptr(unsafe.Pointer(&wfx)),
		0, 0, 0,
	)
	if ret != 0 {
		return fmt.Errorf("waveOutOpen failed (code %d)", ret)
	}
	defer waveOutClose.Call(handle)
	// Device IDs can be reassigned between enumeration and open.
	if cableReady != nil && !isCableDevice(handle) {
		return ErrCableMissing
	}

	const numBufs = 4
	var bufs [numBufs][FrameBytes]byte
	var hdrs [numBufs]waveHdr
	var pin runtime.Pinner
	pin.Pin(&bufs)
	pin.Pin(&hdrs)
	defer pin.Unpin()
	prepared := 0
	defer func() {
		waveOutReset.Call(handle)
		for i := range prepared {
			waveOutUnprepareHeader.Call(handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i]))
		}
	}()
	for i := range numBufs {
		hdrs[i] = waveHdr{
			Data:         uintptr(unsafe.Pointer(&bufs[i][0])),
			BufferLength: FrameBytes,
		}
		if r, _, _ := waveOutPrepareHeader.Call(handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); r != 0 {
			return fmt.Errorf("waveOutPrepareHeader failed (code %d)", r)
		}
		prepared++
		// Mark initially done so the loop fills them cleanly.
		hdrs[i].Flags |= 0x00000001 // WHDR_DONE
	}
	if cableReady != nil {
		cableReady()
	}

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	var lastMic time.Time
	defer func() {
		if !lastMic.IsZero() {
			err = errors.Join(err, RestoreAudioDefaults())
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return nil
		case now := <-ticker.C:
			if !lastMic.IsZero() && now.Sub(lastMic) > time.Second {
				if err := RestoreAudioDefaults(); err != nil {
					return err
				}
				lastMic = time.Time{}
			}
			for i := range numBufs {
				if hdrs[i].Flags&0x00000001 == 0 {
					continue
				}
				if !mixer.Pop(bufs[i][:]) {
					continue
				}
				hdrs[i].Flags &^= 0x00000001
				if r, _, _ := waveOutWrite.Call(handle, uintptr(unsafe.Pointer(&hdrs[i])), unsafe.Sizeof(hdrs[i])); r != 0 {
					return fmt.Errorf("waveOutWrite failed (code %d)", r)
				}
				if cableReady != nil {
					if lastMic.IsZero() {
						if ctx.Err() != nil {
							return nil
						}
						lastMic = now
						if err := useCableInput(); err != nil {
							return err
						}
					}
					lastMic = now
				}
			}
		}
	}
}

// Capture uses WASAPI Loopback to capture system output audio on Windows without virtual drivers.
func (winEngine) Capture(ctx context.Context, _ bool, onFrame func([]byte)) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := coInitializeEx.Call(0, 0x0) // COINIT_MULTITHREADED
	if hr == 0 || hr == 1 {
		defer coUninitialize.Call()
	}

	var enumerator *comObj
	hr, _, _ = coCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidMMDeviceEnumerator)),
		0,
		23, // CLSCTX_ALL
		uintptr(unsafe.Pointer(&iidIMMDeviceEnumerator)),
		uintptr(unsafe.Pointer(&enumerator)),
	)
	if int32(hr) < 0 || enumerator == nil {
		return fmt.Errorf("WASAPI CoCreateInstance failed: 0x%x", uint32(hr))
	}
	defer enumerator.release()

	// IMMDeviceEnumerator::GetDefaultAudioEndpoint (vtable index 4): eRender=0, eConsole=0
	var device *comObj
	hr, _, _ = syscall.SyscallN(enumerator.method(4), uintptr(unsafe.Pointer(enumerator)), 0, 0, uintptr(unsafe.Pointer(&device)))
	if int32(hr) < 0 || device == nil {
		return fmt.Errorf("WASAPI GetDefaultAudioEndpoint failed: 0x%x", uint32(hr))
	}
	defer device.release()

	// IMMDevice::Activate (vtable index 3)
	var client *comObj
	hr, _, _ = syscall.SyscallN(device.method(3), uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&iidIAudioClient)), 23, 0, uintptr(unsafe.Pointer(&client)))
	if int32(hr) < 0 || client == nil {
		return fmt.Errorf("WASAPI Activate IAudioClient failed: 0x%x", uint32(hr))
	}
	defer client.release()

	// IAudioClient::GetMixFormat (vtable index 8)
	var mixFmt *waveFormatEx
	hr, _, _ = syscall.SyscallN(client.method(8), uintptr(unsafe.Pointer(client)), uintptr(unsafe.Pointer(&mixFmt)))
	if int32(hr) < 0 || mixFmt == nil {
		return fmt.Errorf("WASAPI GetMixFormat failed: 0x%x", uint32(hr))
	}
	defer coTaskMemFree.Call(uintptr(unsafe.Pointer(mixFmt)))

	srcRate := int(mixFmt.SamplesPerSec)
	srcCh := int(mixFmt.Channels)
	srcBits := int(mixFmt.BitsPerSample)
	srcFloat := mixFmt.FormatTag == 3 || (mixFmt.FormatTag == 0xFFFE && srcBits == 32)
	if srcRate == 0 || srcCh == 0 || (srcBits != 16 && srcBits != 32) {
		return fmt.Errorf("unsupported WASAPI mix format: rate=%d ch=%d bits=%d tag=%d", srcRate, srcCh, srcBits, mixFmt.FormatTag)
	}

	// IAudioClient::Initialize (vtable index 3): AUDCLNT_SHAREMODE_SHARED=0, AUDCLNT_STREAMFLAGS_LOOPBACK=0x00020000
	const hnsBuffer = 200000 // 20ms in 100ns units
	hr, _, _ = syscall.SyscallN(
		client.method(3),
		uintptr(unsafe.Pointer(client)),
		0,
		0x00020000,
		hnsBuffer,
		0,
		uintptr(unsafe.Pointer(mixFmt)),
		0,
	)
	if int32(hr) < 0 {
		return fmt.Errorf("WASAPI Initialize loopback failed: 0x%x", uint32(hr))
	}

	// IAudioClient::GetService (vtable index 14) -> IAudioCaptureClient
	var capture *comObj
	hr, _, _ = syscall.SyscallN(client.method(14), uintptr(unsafe.Pointer(client)), uintptr(unsafe.Pointer(&iidIAudioCaptureClient)), uintptr(unsafe.Pointer(&capture)))
	if int32(hr) < 0 || capture == nil {
		return fmt.Errorf("WASAPI GetService IAudioCaptureClient failed: 0x%x", uint32(hr))
	}
	defer capture.release()

	// IAudioClient::Start (vtable index 10)
	hr, _, _ = syscall.SyscallN(client.method(10), uintptr(unsafe.Pointer(client)))
	if int32(hr) < 0 {
		return fmt.Errorf("WASAPI Start failed: 0x%x", uint32(hr))
	}
	defer syscall.SyscallN(client.method(11), uintptr(unsafe.Pointer(client))) // Stop

	var pending []byte
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			for {
				var packetFrames uint32
				// IAudioCaptureClient::GetNextPacketSize (vtable index 5)
				hr, _, _ = syscall.SyscallN(capture.method(5), uintptr(unsafe.Pointer(capture)), uintptr(unsafe.Pointer(&packetFrames)))
				if int32(hr) < 0 {
					return errors.New("WASAPI capture stream interrupted")
				}
				if packetFrames == 0 {
					break
				}
				var dataPtr uintptr
				var numFrames, flags uint32
				// IAudioCaptureClient::GetBuffer (vtable index 3)
				hr, _, _ = syscall.SyscallN(
					capture.method(3),
					uintptr(unsafe.Pointer(capture)),
					uintptr(unsafe.Pointer(&dataPtr)),
					uintptr(unsafe.Pointer(&numFrames)),
					uintptr(unsafe.Pointer(&flags)),
					0, 0,
				)
				if int32(hr) < 0 {
					break
				}
				if numFrames > 0 {
					byteLen := int(numFrames) * srcCh * (srcBits / 8)
					silent := flags&0x2 != 0 || dataPtr == 0 // AUDCLNT_BUFFERFLAGS_SILENT
					if !silent {
						raw := unsafe.Slice((*byte)(unsafe.Add(unsafe.Pointer(nil), dataPtr)), byteLen)
						pending = appendConvertedPCM(pending, raw, srcRate, srcCh, srcBits, srcFloat)
					} else {
						outFrames := int(numFrames) * SampleRate / srcRate
						if outFrames > 0 {
							pending = append(pending, make([]byte, outFrames*Channels*2)...)
						}
					}
				}
				// IAudioCaptureClient::ReleaseBuffer (vtable index 4)
				syscall.SyscallN(capture.method(4), uintptr(unsafe.Pointer(capture)), uintptr(numFrames))

				for len(pending) >= FrameBytes {
					onFrame(pending[:FrameBytes])
					pending = pending[FrameBytes:]
				}
			}
		}
	}
}

func appendConvertedPCM(dst, src []byte, srcRate, srcCh, srcBits int, isFloat bool) []byte {
	bytesPerSample := srcBits / 8
	frameStride := srcCh * bytesPerSample
	if frameStride == 0 {
		return dst
	}
	srcFrames := len(src) / frameStride
	if srcFrames == 0 {
		return dst
	}
	outFrames := srcFrames
	if srcRate != SampleRate {
		outFrames = int(math.Round(float64(srcFrames) * float64(SampleRate) / float64(srcRate)))
	}
	if outFrames <= 0 {
		return dst
	}
	start := len(dst)
	dst = append(dst, make([]byte, outFrames*4)...)
	ratio := float64(srcFrames) / float64(outFrames)

	readSample := func(frame, ch int) int16 {
		if ch >= srcCh {
			ch = 0
		}
		off := frame*frameStride + ch*bytesPerSample
		if off+bytesPerSample > len(src) {
			return 0
		}
		if isFloat && bytesPerSample == 4 {
			v := math.Float32frombits(binary.LittleEndian.Uint32(src[off:]))
			if v > 1 {
				v = 1
			} else if v < -1 {
				v = -1
			}
			return int16(v * 32767)
		}
		if bytesPerSample == 2 {
			return int16(binary.LittleEndian.Uint16(src[off:]))
		}
		if bytesPerSample == 4 {
			return int16(int32(binary.LittleEndian.Uint32(src[off:])) >> 16)
		}
		return 0
	}

	for i := range outFrames {
		sf := int(float64(i) * ratio)
		if sf >= srcFrames {
			sf = srcFrames - 1
		}
		l := readSample(sf, 0)
		r := readSample(sf, 1)
		off := start + i*4
		binary.LittleEndian.PutUint16(dst[off:], uint16(l))
		binary.LittleEndian.PutUint16(dst[off+2:], uint16(r))
	}
	return dst
}
