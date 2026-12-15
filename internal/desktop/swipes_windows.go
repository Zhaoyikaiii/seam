// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"syscall"
	"unsafe"
)

// Raw Input observes a swipe but does not stop the shell from acting on
// it. TouchpadGesturesController lets the foreground process claim just
// these manipulations. Keep using the raw contacts for recognition.
const (
	threeFingerManipulations = 1
	fourFingerManipulations  = 2
	swipeKinds               = threeFingerManipulations | fourFingerManipulations
)

var (
	winrt                  = syscall.NewLazyDLL("combase.dll")
	roInitialize           = winrt.NewProc("RoInitialize")
	roUninitialize         = winrt.NewProc("RoUninitialize")
	windowsCreateString    = winrt.NewProc("WindowsCreateString")
	windowsDeleteString    = winrt.NewProc("WindowsDeleteString")
	roGetActivationFactory = winrt.NewProc("RoGetActivationFactory")
	systemParametersInfo   = user32.NewProc("SystemParametersInfoW")
	setForegroundWindow    = user32.NewProc("SetForegroundWindow")
	showWindow             = user32.NewProc("ShowWindow")
	attachThreadInput      = user32.NewProc("AttachThreadInput")
	sendMessageTimeout     = user32.NewProc("SendMessageTimeoutW")
)

// IInspectable's six slots precede IsSupported/CreateForProcess on the
// factory, and get/put_Enabled and get/put_SupportedGestures on the instance.
type swipeInterface struct {
	vtbl *[10]uintptr
}

func (o *swipeInterface) release() {
	syscall.SyscallN(o.vtbl[2], uintptr(unsafe.Pointer(o)))
}

func (o *swipeInterface) enable(on bool) bool {
	var v uintptr
	if on {
		v = 1
	}
	hr, _, _ := syscall.SyscallN(o.vtbl[7], uintptr(unsafe.Pointer(o)), v)
	return int32(hr) >= 0
}

func newSwipeController() *swipeInterface {
	name, _ := syscall.UTF16FromString("Windows.UI.Input.TouchpadGesturesController")
	var class uintptr
	hr, _, _ := windowsCreateString.Call(uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)-1), uintptr(unsafe.Pointer(&class)))
	if int32(hr) < 0 {
		return nil
	}
	defer windowsDeleteString.Call(class)
	iid := syscall.GUID{Data1: 0x207ef171, Data2: 0x1a73, Data3: 0x51cd, Data4: [8]byte{0xa6, 0x94, 0x88, 0x40, 0xe0, 0x9d, 0xba, 0xfa}}
	var factory *swipeInterface
	hr, _, _ = roGetActivationFactory.Call(class, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&factory)))
	if int32(hr) < 0 || factory == nil {
		return nil
	}
	defer factory.release()
	var supported byte
	hr, _, _ = syscall.SyscallN(factory.vtbl[6], uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(&supported)))
	if int32(hr) < 0 || supported == 0 {
		return nil
	}
	var controller *swipeInterface
	hr, _, _ = syscall.SyscallN(factory.vtbl[7], uintptr(unsafe.Pointer(factory)), uintptr(unsafe.Pointer(&controller)))
	if int32(hr) < 0 || controller == nil {
		return nil
	}
	hr, _, _ = syscall.SyscallN(controller.vtbl[9], uintptr(unsafe.Pointer(controller)), swipeKinds)
	if int32(hr) < 0 || !controller.enable(false) {
		controller.release()
		return nil
	}
	return controller
}

type winSwipeCapture struct {
	controller       *swipeInterface
	window, previous uintptr
	active           bool
}

// Hand off focus once when the user crosses screens. The hook thread is
// normally in the background. Share focus only for the activation call,
// never while processing input, and skip busy or newly selected windows.
func (s *winSwipeCapture) activate() bool {
	s.previous, _, _ = getForegroundWindow.Call()
	showWindow.Call(s.window, 5) // SW_SHOW
	if ok, _, _ := setForegroundWindow.Call(s.window); ok != 0 {
		return true
	}
	current, _, _ := getForegroundWindow.Call()
	if current == s.window {
		return true
	}
	if current == 0 || current != s.previous {
		return false
	}
	// WM_NULL, SMTO_ABORTIFHUNG | SMTO_BLOCK, 40 ms.
	if ok, _, _ := sendMessageTimeout.Call(current, 0, 0, 0, 3, 40, 0); ok == 0 {
		return false
	}
	thread, _, _ := getCurrentThreadID.Call()
	other, _, _ := getWindowThread.Call(current, 0)
	if other == 0 || thread == other {
		return false
	}
	if ok, _, _ := attachThreadInput.Call(thread, other, 1); ok == 0 {
		return false
	}
	defer attachThreadInput.Call(thread, other, 0)
	if now, _, _ := getForegroundWindow.Call(); now != current {
		return now == s.window
	}
	ok, _, _ := setForegroundWindow.Call(s.window)
	return ok != 0
}

// Create and release on the existing input thread with its message loop.
// Unsupported Windows builds and machines without a precision touchpad
// retain the existing Raw Input behavior without changing system settings.
func openWinSwipeCapture(module uintptr) *winSwipeCapture {
	// SPI_GETTOUCHPADPARAMETERS, TOUCHPAD_PARAMETERS_V1.
	params := [11]uint32{1}
	ok, _, _ := systemParametersInfo.Call(0xae, unsafe.Sizeof(params), uintptr(unsafe.Pointer(&params[0])), 0)
	if ok == 0 || params[1] < 3 || params[3]&1 == 0 || roInitialize.Find() != nil {
		return nil
	}
	hr, _, _ := roInitialize.Call(0) // RO_INIT_SINGLETHREADED
	if int32(hr) < 0 {
		return nil
	}
	controller := newSwipeController()
	if controller == nil {
		roUninitialize.Call()
		return nil
	}
	// A message-only window cannot be activated. Use a zero-sized tool
	// window only while Seam is forwarding both keyboard and pointer.
	class, _ := syscall.UTF16PtrFromString("STATIC")
	title, _ := syscall.UTF16PtrFromString("Seam")
	window, _, _ := createWindowExW.Call(0x80, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		0x80000000, 0, 0, 0, 0, 0, 0, module, 0)
	if window == 0 {
		controller.release()
		roUninitialize.Call()
		return nil
	}
	return &winSwipeCapture{controller: controller, window: window}
}

func (s *winSwipeCapture) setActive(on bool) {
	if s == nil || s.active == on {
		return
	}
	if on {
		if !s.controller.enable(true) {
			return
		}
		if !s.activate() {
			s.controller.enable(false)
			showWindow.Call(s.window, 0)
			s.previous = 0
			return
		}
	} else {
		s.controller.enable(false)
		// Never override a window the user selected during the crossing.
		if current, _, _ := getForegroundWindow.Call(); current == s.window && s.previous != 0 {
			setForegroundWindow.Call(s.previous)
		}
		showWindow.Call(s.window, 0) // SW_HIDE
		s.previous = 0
	}
	s.active = on
}

func (s *winSwipeCapture) close() {
	if s != nil {
		s.setActive(false)
		destroyWindow.Call(s.window)
		s.controller.release()
		roUninitialize.Call()
	}
}
