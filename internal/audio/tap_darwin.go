// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type propertyAddress struct{ selector, scope, element uint32 }

var (
	createTap                  func(objc.ID, *uint32) int32
	destroyTap                 func(uint32) int32
	createAggregate            func(objc.ID, *uint32) int32
	destroyAggregate           func(uint32) int32
	readFormat                 func(uint32, *propertyAddress, uint32, uintptr, *uint32, *audioStreamBasicDescription) int32
	readProcessObject          func(uint32, *propertyAddress, uint32, *int32, *uint32, *uint32) int32
	createIO                   func(uint32, uintptr, *tapStream, *uintptr) int32
	destroyIO, startIO, stopIO func(uint32, uintptr) int32
)

func bindTap(ca uintptr) {
	purego.RegisterLibFunc(&createTap, ca, "AudioHardwareCreateProcessTap")
	purego.RegisterLibFunc(&destroyTap, ca, "AudioHardwareDestroyProcessTap")
	purego.RegisterLibFunc(&createAggregate, ca, "AudioHardwareCreateAggregateDevice")
	purego.RegisterLibFunc(&destroyAggregate, ca, "AudioHardwareDestroyAggregateDevice")
	purego.RegisterLibFunc(&readFormat, ca, "AudioObjectGetPropertyData")
	purego.RegisterLibFunc(&readProcessObject, ca, "AudioObjectGetPropertyData")
	purego.RegisterLibFunc(&createIO, ca, "AudioDeviceCreateIOProcID")
	purego.RegisterLibFunc(&destroyIO, ca, "AudioDeviceDestroyIOProcID")
	purego.RegisterLibFunc(&startIO, ca, "AudioDeviceStart")
	purego.RegisterLibFunc(&stopIO, ca, "AudioDeviceStop")
}

func ns(s string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), s)
}

func tapDevice(uuid objc.ID) objc.ID {
	dict := objc.ID(objc.GetClass("NSMutableDictionary"))
	sub := dict.Send(objc.RegisterName("dictionary"))
	dev := dict.Send(objc.RegisterName("dictionary"))
	set := objc.RegisterName("setObject:forKey:")
	yes := objc.ID(objc.GetClass("NSNumber")).Send(objc.RegisterName("numberWithBool:"), true)
	sub.Send(set, uuid, ns("uid"))
	sub.Send(set, yes, ns("drift"))
	taps := objc.ID(objc.GetClass("NSArray")).Send(objc.RegisterName("arrayWithObject:"), sub)
	dev.Send(set, taps, ns("taps"))
	dev.Send(set, yes, ns("private"))
	dev.Send(set, yes, ns("tapautostart"))
	dev.Send(set, ns("Seam Audio"), ns("name"))
	dev.Send(set, objc.ID(objc.GetClass("NSUUID")).Send(objc.RegisterName("UUID")).Send(objc.RegisterName("UUIDString")), ns("uid"))
	return dev
}

// A global tap also intercepts output written to virtual devices. Exclude
// this process so a muted system mix cannot silence BlackHole or feed the
// remote microphone back through the remote speakers. CATapDescription
// takes Core Audio object IDs, not operating system PIDs.
func audioProcessID() (uint32, error) {
	pid := int32(os.Getpid())
	addr := propertyAddress{0x69643270, globalScope, 0} // id2p
	var process uint32
	size := uint32(unsafe.Sizeof(process))
	status := readProcessObject(1, &addr, uint32(unsafe.Sizeof(pid)), &pid, &size, &process)
	if status != 0 || process == 0 {
		return 0, fmt.Errorf("Core Audio process lookup failed (%d)", status)
	}
	return process, nil
}

func systemTapDescription(muteLocal bool) (objc.ID, error) {
	sel := objc.RegisterName
	process, err := audioProcessID()
	if err != nil {
		return 0, err
	}
	number := objc.ID(objc.GetClass("NSNumber")).Send(sel("numberWithUnsignedInt:"), process)
	excluded := objc.ID(objc.GetClass("NSArray")).Send(sel("arrayWithObject:"), number)
	desc := objc.ID(objc.GetClass("CATapDescription")).Send(sel("alloc")).Send(sel("initStereoGlobalTapButExcludeProcesses:"), excluded)
	if desc == 0 {
		return 0, errors.New("无法创建 CATapDescription")
	}
	desc.Send(sel("setPrivate:"), true)
	desc.Send(sel("setName:"), ns("Seam"))
	if muteLocal {
		desc.Send(sel("setMuteBehavior:"), 2)
	} // CATapMutedWhenTapped
	return desc, nil
}

func (darwinEngine) Capture(ctx context.Context, muteLocal bool, onFrame func([]byte)) error {
	if err := loadDarwinAudio(); err != nil {
		return err
	}
	if !hasProcessTap {
		return errors.New("系统音频采集需要 macOS 14.2 或更高版本")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sel := objc.RegisterName
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	desc, err := systemTapDescription(muteLocal)
	if err != nil {
		return err
	}
	defer desc.Send(sel("release"))
	var tap, device uint32
	if s := createTap(desc, &tap); s != 0 {
		return fmt.Errorf("AudioHardwareCreateProcessTap (%d)，请检查系统音频录制权限", s)
	}
	defer destroyTap(tap)
	uuid := desc.Send(sel("UUID")).Send(sel("UUIDString"))
	if s := createAggregate(tapDevice(uuid), &device); s != 0 {
		return fmt.Errorf("AudioHardwareCreateAggregateDevice (%d)", s)
	}
	defer destroyAggregate(device)
	var format audioStreamBasicDescription
	size := uint32(unsafe.Sizeof(format))
	addr := propertyAddress{0x73666d74, 0x696e7074, 0} // sfmt, inpt, main
	if s := readFormat(device, &addr, 0, 0, &size, &format); s != 0 {
		return fmt.Errorf("Core Audio input format (%d)", s)
	}
	if format.FormatID != 0x6c70636d || format.FormatFlags&1 == 0 || format.BitsPerChannel != 32 || format.ChannelsPerFrame != 2 || format.SampleRate <= 0 {
		return fmt.Errorf("不支持的系统音频格式 %+v", format)
	}
	stream := &tapStream{rate: format.SampleRate, frames: make(chan [FrameBytes]byte, 4)}
	var pin runtime.Pinner
	pin.Pin(stream)
	defer pin.Unpin()
	var proc uintptr
	if s := createIO(device, tapCallback, stream, &proc); s != 0 {
		return fmt.Errorf("AudioDeviceCreateIOProcID (%d)", s)
	}
	defer destroyIO(device, proc)
	if s := startIO(device, proc); s != 0 {
		return fmt.Errorf("AudioDeviceStart (%d)，请检查系统音频录制权限", s)
	}
	defer stopIO(device, proc)
	for {
		select {
		case <-ctx.Done():
			return nil
		case frame := <-stream.frames:
			onFrame(frame[:])
		}
	}
}

type tapBuffer struct {
	channels, bytes uint32
	data            *float32
}
type tapBuffers struct {
	count   uint32
	buffers [2]tapBuffer
}
type tapStream struct {
	rate, phase  float64
	prevL, prevR float32
	ready        bool
	offset       int
	frame        [FrameBytes]byte
	frames       chan [FrameBytes]byte
}

// 音频回调只复制样本到有界队列，不等待网络或持有路由锁。
var tapCallback = purego.NewCallback(func(_ uint32, _ uintptr, in *tapBuffers, _ uintptr, _ uintptr, _ uintptr, stream *tapStream) int32 {
	if in != nil {
		stream.consume(in)
	}
	return 0
})

func (s *tapStream) consume(in *tapBuffers) {
	if in.count == 0 {
		return
	}
	a := in.buffers[0]
	if a.data == nil {
		return
	}
	x := unsafe.Slice(a.data, a.bytes/4)
	if in.count == 1 && a.channels == 2 {
		for i := 1; i < len(x); i += 2 {
			s.sample(x[i-1], x[i])
		}
	} else if in.count == 2 && a.channels == 1 {
		b := in.buffers[1]
		if b.data == nil || b.channels != 1 {
			return
		}
		y := unsafe.Slice(b.data, b.bytes/4)
		for i := 0; i < min(len(x), len(y)); i++ {
			s.sample(x[i], y[i])
		}
	}
}

func pcm16(x float32) uint16 { return uint16(int16(max(-32768, min(32767, x*32768)))) }

func (s *tapStream) sample(l, r float32) {
	if s.rate == SampleRate {
		s.write(l, r)
		return
	}
	// 用整数采样率作为相位步长，跨回调保留上一帧，不在分块边界重置。
	if !s.ready {
		s.prevL, s.prevR, s.ready = l, r, true
	}
	for s.phase < SampleRate {
		f := float32(s.phase / SampleRate)
		s.write(s.prevL+(l-s.prevL)*f, s.prevR+(r-s.prevR)*f)
		s.phase += s.rate
	}
	s.phase -= SampleRate
	s.prevL, s.prevR = l, r
}

func (s *tapStream) write(l, r float32) {
	binary.LittleEndian.PutUint16(s.frame[s.offset:], pcm16(l))
	binary.LittleEndian.PutUint16(s.frame[s.offset+2:], pcm16(r))
	s.offset += 4
	if s.offset == FrameBytes {
		select {
		case s.frames <- s.frame:
		default:
		}
		s.offset = 0
	}
}
