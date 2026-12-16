// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows Core Audio endpoints. An ID survives changes to WinMM device order.
type endpoint struct{ ID, Name string }

const (
	playback  = 0
	recording = 1
)

type endpointAPI interface {
	current(flow, role int) (endpoint, error)
	active(flow int) ([]endpoint, error)
	set(id string, role int) error
}

var (
	clsidPolicyConfigClient = guid{0x870af99c, 0x171d, 0x4f9e, [8]byte{0xaf, 0x0d, 0xe6, 0x3d, 0xf4, 0x0c, 0x2b, 0xc9}}
	iidPolicyConfig         = guid{0xf8679f50, 0x850a, 0x41cf, [8]byte{0x9c, 0x72, 0x43, 0x0f, 0x29, 0x02, 0x90, 0xc8}}
	propVariantClear        = ole32.NewProc("PropVariantClear")
)

type endpointEnumerator struct{ *comObj }

func createAudioCOM(class, iid *guid) (*comObj, error) {
	var obj *comObj
	hr, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(class)), 0, 23, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&obj)))
	if int32(hr) < 0 || obj == nil {
		return nil, fmt.Errorf("audio CoCreateInstance: 0x%x", uint32(hr))
	}
	return obj, nil
}

func withEndpoints(run func(endpointAPI) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := coInitializeEx.Call(0, 0)
	if hr == 0 || hr == 1 {
		defer coUninitialize.Call()
	} else if uint32(hr) != 0x80010106 {
		return fmt.Errorf("audio CoInitializeEx: 0x%x", uint32(hr))
	}
	obj, err := createAudioCOM(&clsidMMDeviceEnumerator, &iidIMMDeviceEnumerator)
	if err != nil {
		return err
	}
	defer obj.release()
	return run(endpointEnumerator{obj})
}

func describeEndpoint(device *comObj) (endpoint, error) {
	defer device.release()
	var id *uint16
	hr, _, _ := syscall.SyscallN(device.method(5), uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&id)))
	if int32(hr) < 0 || id == nil {
		return endpoint{}, fmt.Errorf("IMMDevice.GetId: 0x%x", uint32(hr))
	}
	defer coTaskMemFree.Call(uintptr(unsafe.Pointer(id)))
	var store *comObj
	hr, _, _ = syscall.SyscallN(device.method(4), uintptr(unsafe.Pointer(device)), 0, uintptr(unsafe.Pointer(&store)))
	if int32(hr) < 0 || store == nil {
		return endpoint{}, fmt.Errorf("IMMDevice.OpenPropertyStore: 0x%x", uint32(hr))
	}
	defer store.release()
	// PKEY_Device_FriendlyName, VT_LPWSTR
	key := struct {
		format guid
		id     uint32
	}{guid{0xa45c254e, 0xdf1c, 0x4efd, [8]byte{0x80, 0x20, 0x67, 0xd1, 0x46, 0xa8, 0x50, 0xe0}}, 14}
	var value struct {
		kind     uint16
		reserved [3]uint16
		text     *uint16
		extra    uintptr
	}
	hr, _, _ = syscall.SyscallN(store.method(5), uintptr(unsafe.Pointer(store)), uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(&value)))
	defer propVariantClear.Call(uintptr(unsafe.Pointer(&value)))
	if int32(hr) < 0 || value.kind != 31 || value.text == nil {
		return endpoint{}, fmt.Errorf("audio FriendlyName: 0x%x", uint32(hr))
	}
	return endpoint{windows.UTF16PtrToString(id), windows.UTF16PtrToString(value.text)}, nil
}

func (e endpointEnumerator) current(flow, role int) (endpoint, error) {
	var device *comObj
	hr, _, _ := syscall.SyscallN(e.method(4), uintptr(unsafe.Pointer(e.comObj)), uintptr(flow), uintptr(role), uintptr(unsafe.Pointer(&device)))
	if int32(hr) < 0 || device == nil {
		return endpoint{}, fmt.Errorf("GetDefaultAudioEndpoint: 0x%x", uint32(hr))
	}
	return describeEndpoint(device)
}

func (e endpointEnumerator) active(flow int) ([]endpoint, error) {
	var collection *comObj
	hr, _, _ := syscall.SyscallN(e.method(3), uintptr(unsafe.Pointer(e.comObj)), uintptr(flow), 1, uintptr(unsafe.Pointer(&collection)))
	if int32(hr) < 0 || collection == nil {
		return nil, fmt.Errorf("EnumAudioEndpoints: 0x%x", uint32(hr))
	}
	defer collection.release()
	var count uint32
	hr, _, _ = syscall.SyscallN(collection.method(3), uintptr(unsafe.Pointer(collection)), uintptr(unsafe.Pointer(&count)))
	if int32(hr) < 0 {
		return nil, fmt.Errorf("GetCount: 0x%x", uint32(hr))
	}
	var devices []endpoint
	for i := range count {
		var device *comObj
		hr, _, _ = syscall.SyscallN(collection.method(4), uintptr(unsafe.Pointer(collection)), uintptr(i), uintptr(unsafe.Pointer(&device)))
		if int32(hr) < 0 || device == nil {
			continue
		}
		if d, err := describeEndpoint(device); err == nil {
			devices = append(devices, d)
		}
	}
	return devices, nil
}

// IPolicyConfig::SetDefaultEndpoint. Always read the endpoint back since
// this interface is not available on all versions of Windows.
func (endpointEnumerator) set(id string, role int) error {
	policy, err := createAudioCOM(&clsidPolicyConfigClient, &iidPolicyConfig)
	if err != nil {
		return err
	}
	defer policy.release()
	ptr, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return err
	}
	hr, _, _ := syscall.SyscallN(policy.method(13), uintptr(unsafe.Pointer(policy)), uintptr(unsafe.Pointer(ptr)), uintptr(role))
	if int32(hr) < 0 {
		return fmt.Errorf("SetDefaultEndpoint: 0x%x", uint32(hr))
	}
	return nil
}
