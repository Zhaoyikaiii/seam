// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"seam/internal/protocol"
)

var (
	clipboardSequence = user32.NewProc("GetClipboardSequenceNumber")
	registerFormat    = user32.NewProc("RegisterClipboardFormatW")
	pngFormat         = clipboardFormat("PNG")
	privateFormat     = clipboardFormat("ExcludeClipboardContentFromMonitorProcessing")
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

const dibClipboard = 8

func clipboardFormat(name string) uintptr {
	ptr, _ := syscall.UTF16PtrFromString(name)
	format, _, _ := registerFormat.Call(uintptr(unsafe.Pointer(ptr)))
	return format
}

func (d *winDesktop) ClipboardVersion() uint64 {
	v, _, _ := clipboardSequence.Call()
	return uint64(v)
}

func hasFormat(format uintptr) bool {
	ok, _, _ := isClipboardFormat.Call(format)
	return ok != 0 && format != 0
}

// The memory behind the returned handle is owned by the clipboard.
// Copy it while locked, and close the clipboard before image conversion.
func winClipboardBytes(format uintptr, limit uintptr) ([]byte, error) {
	data, _, err := getClipboardData.Call(format)
	if data == 0 {
		return nil, winError("GetClipboardData", err)
	}
	size, _, _ := globalSize.Call(data)
	if size == 0 || size > limit {
		return nil, ErrNoText
	}
	ptr, _, err := globalLock.Call(data)
	if ptr == 0 {
		return nil, winError("GlobalLock", err)
	}
	defer globalUnlock.Call(data)
	return slices.Clone(lockedBytes(ptr, size)), nil
}

func readWinClipboard(images bool) (ClipboardContent, []byte, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var c ClipboardContent
	if err := openWinClipboard(0); err != nil {
		return c, nil, err
	}
	defer closeClipboard.Call()
	if hasFormat(privateFormat) || hasFormat(15) { // CF_HDROP: files
		return c, nil, ErrNoText
	}
	if images {
		if hasFormat(pngFormat) {
			c.PNG, _ = winClipboardBytes(pngFormat, MaxClipboardPNG)
			if c.Valid() {
				return c, nil, nil
			}
			c.PNG = nil
		}
		if hasFormat(dibClipboard) {
			data, err := winClipboardBytes(dibClipboard, maxDIBSize)
			return c, data, err
		}
	}
	if !hasFormat(unicodeClipboard) {
		return c, nil, ErrNoText
	}
	raw, err := winClipboardBytes(unicodeClipboard, 4*protocol.MaxText+16)
	if err != nil || len(raw) < 2 {
		return c, nil, ErrNoText
	}
	units := unsafe.Slice((*uint16)(unsafe.Pointer(&raw[0])), len(raw)/2)
	if i := slices.Index(units, 0); i >= 0 {
		c.Text = strings.ReplaceAll(string(utf16.Decode(units[:i])), "\r\n", "\n")
		if protocol.ValidText(c.Text) {
			return c, nil, nil
		}
	}
	return ClipboardContent{}, nil, ErrNoText
}

func (d *winDesktop) ReadClipboard() (string, error) {
	c, _, err := readWinClipboard(false)
	return c.Text, err
}

func (d *winDesktop) ReadContent() (ClipboardContent, error) {
	c, dib, err := readWinClipboard(true)
	if dib != nil {
		c.PNG, err = dibPNG(dib)
	}
	return c, err
}

func (d *winDesktop) WriteClipboard(text string) error {
	_, err := d.putContent(ClipboardContent{Text: text}, nil)
	return err
}

func (d *winDesktop) WriteContent(c ClipboardContent, version uint64) (uint64, error) {
	return d.putContent(c, &version)
}

type winClipItem struct {
	format uintptr
	data   []byte
	mem    uintptr
}

func (d *winDesktop) putContent(c ClipboardContent, expected *uint64) (uint64, error) {
	var items []winClipItem
	if c.PNG != nil {
		img, err := c.decodeImage()
		if err != nil {
			return 0, err
		}
		if pngFormat != 0 {
			items = append(items, winClipItem{format: pngFormat, data: c.PNG})
		}
		items = append(items, winClipItem{format: dibClipboard, data: encodeDIB(img)})
	} else {
		if !protocol.ValidText(c.Text) {
			return 0, ErrNoText
		}
		text := strings.ReplaceAll(strings.ReplaceAll(c.Text, "\r\n", "\n"), "\n", "\r\n")
		data, err := syscall.UTF16FromString(text)
		if err != nil {
			return 0, err
		}
		items = []winClipItem{{format: unicodeClipboard, data: unsafe.Slice((*byte)(unsafe.Pointer(&data[0])), 2*len(data))}}
	}

	// Allocate every representation before replacing the local clipboard.
	defer func() {
		for _, item := range items {
			if item.mem != 0 {
				globalFree.Call(item.mem)
			}
		}
	}()
	for i, item := range items {
		mem, _, err := globalAlloc.Call(0x42, uintptr(len(item.data))) // movable, zero-initialized
		if mem == 0 {
			return 0, winError("GlobalAlloc", err)
		}
		items[i].mem = mem
		ptr, _, err := globalLock.Call(mem)
		if ptr == 0 {
			return 0, winError("GlobalLock", err)
		}
		copy(lockedBytes(ptr, uintptr(len(item.data))), item.data)
		globalUnlock.Call(mem)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	window, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(&clipboardClass[0])), 0, 0x80000000, 0, 0, 0, 0, 0, 0, 0, 0)
	if window == 0 {
		return 0, winError("create clipboard owner", err)
	}
	defer destroyWindow.Call(window)
	if err := openWinClipboard(window); err != nil {
		return 0, err
	}
	if expected != nil && d.ClipboardVersion() != *expected {
		closeClipboard.Call()
		return 0, ErrClipboardChanged
	}
	if ok, _, err := emptyClipboard.Call(); ok == 0 {
		closeClipboard.Call()
		return 0, winError("EmptyClipboard", err)
	}
	var failed error
	for i, item := range items {
		if ok, _, err := setClipboardData.Call(item.format, item.mem); ok != 0 {
			items[i].mem = 0 // ownership transferred to Windows
		} else {
			failed = winError("SetClipboardData", err)
		}
	}
	// CloseClipboard publishes synthesized formats (for example CF_TEXT
	// from CF_UNICODETEXT) and can advance the clipboard sequence again.
	closeClipboard.Call()
	return d.ClipboardVersion(), failed
}

func lockedBytes(address, length uintptr) []byte {
	pointer := *(**byte)(unsafe.Pointer(&address))
	return unsafe.Slice(pointer, length)
}
