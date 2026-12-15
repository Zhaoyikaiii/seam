// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"deskflow-go/internal/protocol"
)

var (
	openClipboard     = user32.NewProc("OpenClipboard")
	closeClipboard    = user32.NewProc("CloseClipboard")
	getClipboardData  = user32.NewProc("GetClipboardData")
	setClipboardData  = user32.NewProc("SetClipboardData")
	emptyClipboard    = user32.NewProc("EmptyClipboard")
	isClipboardFormat = user32.NewProc("IsClipboardFormatAvailable")
	createWindow      = user32.NewProc("CreateWindowExW")
	destroyWindow     = user32.NewProc("DestroyWindow")
	globalAlloc       = kernel32.NewProc("GlobalAlloc")
	globalFree        = kernel32.NewProc("GlobalFree")
	globalLock        = kernel32.NewProc("GlobalLock")
	globalUnlock      = kernel32.NewProc("GlobalUnlock")
	globalSize        = kernel32.NewProc("GlobalSize")
	clipboardClass    = []uint16{'S', 'T', 'A', 'T', 'I', 'C', 0}
)

const unicodeClipboard = 13

func openWinClipboard(owner uintptr) error {
	var err error
	for i := 0; i < 5; i++ {
		var ok uintptr
		ok, _, err = openClipboard.Call(owner)
		if ok != 0 {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	return winError("OpenClipboard", err)
}

func (d *winDesktop) ReadClipboard() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openWinClipboard(0); err != nil {
		return "", err
	}
	defer closeClipboard.Call()
	if ok, _, _ := isClipboardFormat.Call(unicodeClipboard); ok == 0 {
		return "", ErrNoText
	}
	data, _, err := getClipboardData.Call(unicodeClipboard)
	if data == 0 {
		return "", winError("GetClipboardData", err)
	}
	size, _, _ := globalSize.Call(data)
	if size < 2 {
		return "", ErrNoText
	}
	ptr, _, err := globalLock.Call(data)
	if ptr == 0 {
		return "", winError("GlobalLock", err)
	}
	defer globalUnlock.Call(data)
	raw := lockedUTF16(ptr, min(size/2, 2*protocol.MaxText+1))
	for i, v := range raw {
		if v == 0 {
			text := strings.ReplaceAll(string(utf16.Decode(raw[:i])), "\r\n", "\n")
			if protocol.ValidText(text) {
				return text, nil
			}
			break
		}
	}
	return "", ErrNoText
}

func (d *winDesktop) WriteClipboard(text string) error {
	if !protocol.ValidText(text) {
		return ErrNoText
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	data, err := syscall.UTF16FromString(text)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(&clipboardClass[0])), 0, 0x80000000, 0, 0, 0, 0, 0, 0, 0, 0)
	if window == 0 {
		return winError("create clipboard owner", err)
	}
	defer destroyWindow.Call(window)
	mem, _, err := globalAlloc.Call(2, uintptr(len(data)*2))
	if mem == 0 {
		return winError("GlobalAlloc", err)
	}
	defer func() {
		if mem != 0 {
			globalFree.Call(mem)
		}
	}()
	ptr, _, err := globalLock.Call(mem)
	if ptr == 0 {
		return winError("GlobalLock", err)
	}
	copy(lockedUTF16(ptr, uintptr(len(data))), data)
	globalUnlock.Call(mem)
	if err := openWinClipboard(window); err != nil {
		return err
	}
	defer closeClipboard.Call()
	if ok, _, err := emptyClipboard.Call(); ok == 0 {
		return winError("EmptyClipboard", err)
	}
	if ok, _, err := setClipboardData.Call(unicodeClipboard, mem); ok == 0 {
		return winError("SetClipboardData", err)
	}
	mem = 0 // ownership transferred to Windows
	return nil
}

// GlobalLock supplies a native address. Its memory stays locked while the
// caller uses this slice and is released by GlobalUnlock.
func lockedUTF16(address, length uintptr) []uint16 {
	pointer := *(**uint16)(unsafe.Pointer(&address))
	return unsafe.Slice(pointer, length)
}
