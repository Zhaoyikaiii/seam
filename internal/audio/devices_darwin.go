// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"fmt"
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	globalScope  = 0x676c6f62 // glob
	inputScope   = 0x696e7074 // inpt
	outputScope  = 0x6f757470 // outp
	blackHoleUID = "BlackHole2ch_UID"
)

var (
	readDeviceProperty func(uint32, *propertyAddress, uint32, uintptr, *uint32, unsafe.Pointer) int32
	readDeviceSize     func(uint32, *propertyAddress, uint32, uintptr, *uint32) int32
	aqSetDevice        func(uintptr, uint32, *objc.ID, uint32) int32
)

func bindDevices(ca uintptr) {
	purego.RegisterLibFunc(&readDeviceProperty, ca, "AudioObjectGetPropertyData")
	purego.RegisterLibFunc(&readDeviceSize, ca, "AudioObjectGetPropertyDataSize")
}

func deviceNumber(id, selector uint32) uint32 {
	var value uint32
	size := uint32(4)
	if readDeviceProperty(id, &propertyAddress{selector, globalScope, 0}, 0, 0, &size, unsafe.Pointer(&value)) != 0 {
		return 0
	}
	return value
}

func deviceText(id, selector uint32) string {
	var value objc.ID
	size := uint32(unsafe.Sizeof(value))
	if readDeviceProperty(id, &propertyAddress{selector, globalScope, 0}, 0, 0, &size, unsafe.Pointer(&value)) != 0 || value == 0 {
		return ""
	}
	defer value.Send(objc.RegisterName("release"))
	return objc.Send[string](value, objc.RegisterName("UTF8String"))
}

func hasStreams(id, scope uint32) bool {
	var size uint32
	return readDeviceSize(id, &propertyAddress{0x73746d23, scope, 0}, 0, 0, &size) == 0 && size >= 4 // stm#
}

// Don't select the return path as a microphone, even when a conferencing
// app or macOS has made BlackHole the default input.
func macDevices() (d MicrophoneDevices, inputUID string) {
	if loadDarwinAudio() != nil || readDeviceProperty == nil {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sel := objc.RegisterName
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	list := propertyAddress{0x64657623, globalScope, 0} // dev#
	var size uint32
	if readDeviceSize(1, &list, 0, 0, &size) != 0 || size < 4 {
		return
	}
	ids := make([]uint32, size/4)
	if readDeviceProperty(1, &list, 0, 0, &size, unsafe.Pointer(&ids[0])) != 0 {
		return
	}
	preferred := deviceNumber(1, 0x64496e20) // dIn
	for _, id := range ids {
		if id == 0 || deviceNumber(id, 0x6c69766e) == 0 {
			continue
		} // livn
		uid := deviceText(id, 0x75696420) // uid
		if uid == blackHoleUID {
			if hasStreams(id, outputScope) && hasStreams(id, inputScope) {
				d.Output = "BlackHole 2ch"
			}
			continue
		}
		if uid == "" || (inputUID != "" && id != preferred) || !hasStreams(id, inputScope) {
			continue
		}
		switch deviceNumber(id, 0x7472616e) { // tran
		case 0x76697274, 0x67727570:
			continue // virtual and aggregate devices
		}
		if name := deviceText(id, 0x6c6e616d); name != "" {
			d.Input, inputUID = name, uid
		} // lnam
	}
	if d.Input != "" && loadAVFoundation() == nil {
		switch objc.ID(objc.GetClass("AVCaptureDevice")).Send(sel("authorizationStatusForMediaType:"), ns("soun")) {
		case 1, 2:
			d.Input, inputUID = "", "" // restricted or denied
		}
	}
	return
}

func (darwinEngine) MicrophoneDevices() MicrophoneDevices {
	d, _ := macDevices()
	return d
}

func setQueueDevice(queue uintptr, uid string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	value := ns(uid)
	if status := aqSetDevice(queue, 0x61716364, &value, uint32(unsafe.Sizeof(value))); status != 0 { // aqcd
		return fmt.Errorf("AudioQueueSetProperty(CurrentDevice) failed (%d)", status)
	}
	return nil
}

func (e darwinEngine) RenderMicrophone(ctx context.Context, mixer *Mixer, ready func()) error {
	if e.MicrophoneDevices().Output == "" {
		return ErrCableMissing
	}
	return renderQueue(ctx, mixer, blackHoleUID, ready)
}
