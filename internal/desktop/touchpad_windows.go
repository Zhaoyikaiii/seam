// SPDX-License-Identifier: GPL-2.0-only

//go:build windows

package desktop

import (
	"math"
	"syscall"
	"time"
	"unsafe"

	"seam/internal/protocol"
)

const (
	wmInput        = 0x00FF
	ridInput       = 0x10000003
	ridiPreparsed  = 0x20000005
	rimTypeHID     = 2
	ridevInputSink = 0x00000100
	hidpStatusOK   = 0x00110000

	usagePageGeneric   = 0x01
	usagePageDigitizer = 0x0D
	usageTouchPad      = 0x05
	usageX             = 0x30
	usageY             = 0x31
	usageTipSwitch     = 0x42
	usageContactID     = 0x51
	usageContactCount  = 0x54

	hwndMessage = ^uintptr(2) // (HWND)-3
)

var (
	hidDLL                  = syscall.NewLazyDLL("hid.dll")
	registerClassExW        = user32.NewProc("RegisterClassExW")
	createWindowExW         = user32.NewProc("CreateWindowExW")
	defWindowProcW          = user32.NewProc("DefWindowProcW")
	dispatchMessageW        = user32.NewProc("DispatchMessageW")
	registerRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	getRawInputData         = user32.NewProc("GetRawInputData")
	getRawInputDeviceInfoW  = user32.NewProc("GetRawInputDeviceInfoW")
	hidpGetCaps             = hidDLL.NewProc("HidP_GetCaps")
	hidpGetValueCaps        = hidDLL.NewProc("HidP_GetValueCaps")
	hidpGetUsageValue       = hidDLL.NewProc("HidP_GetUsageValue")
	hidpGetUsages           = hidDLL.NewProc("HidP_GetUsages")
)

type wndClassExW struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type rawInputDevice struct {
	usagePage uint16
	usage     uint16
	flags     uint32
	target    uintptr
}

type rawInputHeader struct {
	typ    uint32
	size   uint32
	device uintptr
	wparam uintptr
}

type hidpCaps struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

type hidpValueCaps struct {
	UsagePage         uint16
	ReportID          uint8
	IsAlias           uint8
	BitField          uint16
	LinkCollection    uint16
	LinkUsage         uint16
	LinkUsagePage     uint16
	IsRange           uint8
	IsStringRange     uint8
	IsDesignatorRange uint8
	IsAbsolute        uint8
	HasNull           uint8
	Reserved          uint8
	BitSize           uint16
	ReportCount       uint16
	Reserved2         [5]uint16
	UnitsExp          uint32
	Units             uint32
	LogicalMin        int32
	LogicalMax        int32
	PhysicalMin       int32
	PhysicalMax       int32
	UsageMin          uint16
	UsageMax          uint16
	StringMin         uint16
	StringMax         uint16
	DesignatorMin     uint16
	DesignatorMax     uint16
	DataIndexMin      uint16
	DataIndexMax      uint16
}

type contactSlot struct {
	linkCollection uint16
	minX, maxX     int32
	minY, maxY     int32
	hasX, hasY     bool
}

type touchpadDeviceInfo struct {
	preparsed     []byte
	slots         []contactSlot
	countLink     uint16
	hasCountField bool
}

type winTouchpad struct {
	hwnd     uintptr
	devices  map[uintptr]*touchpadDeviceInfo
	rec      GestureRecognizer
	pending  []TouchContact
	expected int
	onFrame  func([]TouchContact, time.Time)
	reverse  bool
}

var (
	touchpadClassOnce bool
	touchpadWndProc   = syscall.NewCallback(func(hwnd, msg, wparam, lparam uintptr) uintptr {
		if msg == wmInput {
			if d := currentCapture.Load(); d != nil && d.touchpad != nil {
				d.touchpad.handleWMInput(lparam)
			}
			return 0
		}
		ret, _, _ := defWindowProcW.Call(hwnd, msg, wparam, lparam)
		return ret
	})
)

func openWinTouchpad(module uintptr, onFrame func([]TouchContact, time.Time)) *winTouchpad {
	className, _ := syscall.UTF16PtrFromString("SeamTouchpadSink")
	if !touchpadClassOnce {
		wc := wndClassExW{
			size:      uint32(unsafe.Sizeof(wndClassExW{})),
			wndProc:   touchpadWndProc,
			instance:  module,
			className: className,
		}
		registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		touchpadClassOnce = true
	}
	hwnd, _, _ := createWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		0,
		0, 0, 0, 0, 0,
		hwndMessage, 0, module, 0,
	)
	if hwnd == 0 {
		return nil
	}
	dev := rawInputDevice{
		usagePage: usagePageDigitizer,
		usage:     usageTouchPad,
		flags:     ridevInputSink,
		target:    hwnd,
	}
	ok, _, _ := registerRawInputDevices.Call(
		uintptr(unsafe.Pointer(&dev)),
		1,
		unsafe.Sizeof(dev),
	)
	if ok == 0 {
		destroyWindow.Call(hwnd)
		return nil
	}
	return &winTouchpad{
		hwnd:    hwnd,
		devices: make(map[uintptr]*touchpadDeviceInfo),
		onFrame: onFrame,
		reverse: reverseTouchpadScroll(),
	}
}

func (tp *winTouchpad) close() {
	if tp != nil && tp.hwnd != 0 {
		destroyWindow.Call(tp.hwnd)
		tp.hwnd = 0
	}
}

func (tp *winTouchpad) deviceInfo(hDevice uintptr) *touchpadDeviceInfo {
	if info, ok := tp.devices[hDevice]; ok {
		return info
	}
	var size uint32
	getRawInputDeviceInfoW.Call(hDevice, ridiPreparsed, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 || size > 1<<20 {
		tp.devices[hDevice] = nil
		return nil
	}
	buf := make([]byte, size)
	ret, _, _ := getRawInputDeviceInfoW.Call(hDevice, ridiPreparsed, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if int32(ret) < 0 {
		tp.devices[hDevice] = nil
		return nil
	}
	var caps hidpCaps
	st, _, _ := hidpGetCaps.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&caps)))
	if uint32(st) != hidpStatusOK || caps.NumberInputValueCaps == 0 {
		tp.devices[hDevice] = nil
		return nil
	}
	valCount := caps.NumberInputValueCaps
	valCaps := make([]hidpValueCaps, valCount)
	st, _, _ = hidpGetValueCaps.Call(
		0, // HidP_Input
		uintptr(unsafe.Pointer(&valCaps[0])),
		uintptr(unsafe.Pointer(&valCount)),
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if uint32(st) != hidpStatusOK {
		tp.devices[hDevice] = nil
		return nil
	}
	info := &touchpadDeviceInfo{preparsed: buf}
	byLink := make(map[uint16]*contactSlot)
	for i := uint16(0); i < valCount; i++ {
		vc := valCaps[i]
		usage := vc.UsageMin
		if vc.UsagePage == usagePageDigitizer && usage == usageContactCount {
			info.countLink = vc.LinkCollection
			info.hasCountField = true
			continue
		}
		if vc.UsagePage == usagePageGeneric && (usage == usageX || usage == usageY) && vc.LinkCollection != 0 {
			slot := byLink[vc.LinkCollection]
			if slot == nil {
				slot = &contactSlot{linkCollection: vc.LinkCollection}
				byLink[vc.LinkCollection] = slot
			}
			if usage == usageX {
				slot.minX, slot.maxX, slot.hasX = vc.LogicalMin, vc.LogicalMax, true
			} else {
				slot.minY, slot.maxY, slot.hasY = vc.LogicalMin, vc.LogicalMax, true
			}
		}
	}
	for _, slot := range byLink {
		if slot.hasX && slot.hasY && slot.maxX > slot.minX && slot.maxY > slot.minY {
			info.slots = append(info.slots, *slot)
		}
	}
	if len(info.slots) == 0 {
		tp.devices[hDevice] = nil
		return nil
	}
	tp.devices[hDevice] = info
	return info
}

func (tp *winTouchpad) handleWMInput(lparam uintptr) {
	var size uint32
	hdrSize := unsafe.Sizeof(rawInputHeader{})
	getRawInputData.Call(lparam, ridInput, 0, uintptr(unsafe.Pointer(&size)), hdrSize)
	if size < uint32(hdrSize)+8 || size > 1<<16 {
		return
	}
	buf := make([]byte, size)
	ret, _, _ := getRawInputData.Call(lparam, ridInput, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), hdrSize)
	if int32(ret) < 0 {
		return
	}
	hdr := (*rawInputHeader)(unsafe.Pointer(&buf[0]))
	if hdr.typ != rimTypeHID {
		return
	}
	info := tp.deviceInfo(hdr.device)
	if info == nil {
		return
	}
	sizeHid := *(*uint32)(unsafe.Pointer(&buf[hdrSize]))
	count := *(*uint32)(unsafe.Pointer(&buf[hdrSize+4]))
	rawStart := uint32(hdrSize) + 8
	if sizeHid == 0 || count == 0 || rawStart+sizeHid*count > uint32(len(buf)) {
		return
	}
	now := time.Now()
	for r := uint32(0); r < count; r++ {
		report := buf[rawStart+r*sizeHid : rawStart+(r+1)*sizeHid]
		tp.parseReport(info, report, now)
	}
}

func (tp *winTouchpad) parseReport(info *touchpadDeviceInfo, report []byte, now time.Time) {
	preparsed := uintptr(unsafe.Pointer(&info.preparsed[0]))
	repPtr := uintptr(unsafe.Pointer(&report[0]))
	repLen := uintptr(len(report))

	if info.hasCountField {
		var cnt uint32
		st, _, _ := hidpGetUsageValue.Call(
			0, usagePageDigitizer, uintptr(info.countLink), usageContactCount,
			uintptr(unsafe.Pointer(&cnt)), preparsed, repPtr, repLen,
		)
		if uint32(st) == hidpStatusOK && cnt > 0 {
			tp.pending = tp.pending[:0]
			tp.expected = int(cnt)
		}
	}

	var batch []TouchContact
	for _, slot := range info.slots {
		// Check TipSwitch (finger is actually touching the surface).
		var usages [4]uint16
		usageLen := uint32(len(usages))
		st, _, _ := hidpGetUsages.Call(
			0, usagePageDigitizer, uintptr(slot.linkCollection),
			uintptr(unsafe.Pointer(&usages[0])), uintptr(unsafe.Pointer(&usageLen)),
			preparsed, repPtr, repLen,
		)
		if uint32(st) != hidpStatusOK {
			continue
		}
		tip := false
		for i := uint32(0); i < usageLen; i++ {
			if usages[i] == usageTipSwitch {
				tip = true
				break
			}
		}
		if !tip {
			continue
		}
		var vx, vy, cid uint32
		stX, _, _ := hidpGetUsageValue.Call(0, usagePageGeneric, uintptr(slot.linkCollection), usageX, uintptr(unsafe.Pointer(&vx)), preparsed, repPtr, repLen)
		stY, _, _ := hidpGetUsageValue.Call(0, usagePageGeneric, uintptr(slot.linkCollection), usageY, uintptr(unsafe.Pointer(&vy)), preparsed, repPtr, repLen)
		if uint32(stX) != hidpStatusOK || uint32(stY) != hidpStatusOK {
			continue
		}
		hidpGetUsageValue.Call(0, usagePageDigitizer, uintptr(slot.linkCollection), usageContactID, uintptr(unsafe.Pointer(&cid)), preparsed, repPtr, repLen)
		nx := float64(int32(vx)-slot.minX) / float64(slot.maxX-slot.minX)
		ny := float64(int32(vy)-slot.minY) / float64(slot.maxY-slot.minY)
		batch = append(batch, TouchContact{ID: cid, X: nx, Y: ny})
	}

	var frame []TouchContact
	if info.hasCountField && tp.expected > len(info.slots) {
		tp.pending = append(tp.pending, batch...)
		if len(tp.pending) < tp.expected && len(batch) > 0 {
			return // wait for continuation packet of same multi-touch frame
		}
		frame = tp.pending
		tp.expected = 0
	} else {
		frame = batch
		tp.expected = 0
	}

	tp.onFrame(frame, now)
}

func (d *winDesktop) touchpadFrame(frame []TouchContact, now time.Time) {
	if d.capturePointer {
		if delta := d.scroll.feed(frame, now, d.touchpad.reverse); delta != (protocol.Point{}) {
			d.decide(protocol.Event{Kind: protocol.Wheel, Point: delta})
		}
	}
	if gesture := d.touchpad.rec.Feed(frame, now); gesture != 0 {
		d.decide(protocol.Event{Kind: protocol.Gesture, Key: gesture, Local: true})
	}
}

func reverseTouchpadScroll() bool {
	path, _ := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\PrecisionTouchPad`)
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, path, 0, syscall.KEY_QUERY_VALUE, &key) != nil {
		return false
	}
	defer syscall.RegCloseKey(key)
	name, _ := syscall.UTF16PtrFromString("ScrollDirection")
	var value, kind uint32
	size := uint32(4)
	err := syscall.RegQueryValueEx(key, name, nil, &kind, (*byte)(unsafe.Pointer(&value)), &size)
	return err == nil && kind == syscall.REG_DWORD && size == 4 && value == 1
}

// Precision touchpads can pan the foreground app without producing any
// low-level mouse wheel events. Use the first source that produces scroll
// for each two-finger stroke, leaving local panning entirely to Windows.
type twoFingerScroll struct {
	first, second TouchContact
	last          time.Time
	wheelAt       time.Time
	raw, native   bool
	x, y          float64
}

func (s *twoFingerScroll) duplicateWheel(now time.Time) bool {
	if now.Sub(s.last) < 80*time.Millisecond {
		if s.raw {
			return true
		}
		s.native = true
	}
	s.wheelAt = now
	return false
}

func (s *twoFingerScroll) feed(frame []TouchContact, now time.Time, reverse bool) protocol.Point {
	if len(frame) != 2 {
		*s = twoFingerScroll{}
		return protocol.Point{}
	}
	a, b := frame[0], frame[1]
	if a.ID > b.ID {
		a, b = b, a
	}
	if now.Sub(s.last) > 100*time.Millisecond || a.ID != s.first.ID || b.ID != s.second.ID {
		*s = twoFingerScroll{first: a, second: b, last: now, native: now.Sub(s.wheelAt) < 30*time.Millisecond}
		return protocol.Point{}
	}
	dx1, dy1 := a.X-s.first.X, a.Y-s.first.Y
	dx2, dy2 := b.X-s.second.X, b.Y-s.second.Y
	s.first, s.second, s.last = a, b, now
	if s.native || dx1*dx2+dy1*dy2 < 0 { // opposing fingers indicate a pinch
		return protocol.Point{}
	}
	// Contact coordinates are fractions of the pad. Preserve fractional
	// travel between frames and send complete wheel steps to the peer.
	s.x -= (dx1 + dx2) * 40
	s.y += (dy1 + dy2) * 25
	x, y := math.Trunc(s.x), math.Trunc(s.y)
	s.x -= x
	s.y -= y
	if x != 0 || y != 0 {
		s.raw = true
	}
	if reverse {
		x, y = -x, -y
	}
	return protocol.Point{X: int(x) * 120, Y: int(y) * 120}
}

func injectWinGesture(action uint16) error {
	var keys []uint16
	switch action {
	case protocol.GestureActionMissionControl, protocol.GestureActionAppExpose:
		keys = []uint16{0x5B, 0x09} // Win + Tab (Task View)
	case protocol.GestureActionShowDesktop:
		keys = []uint16{0x5B, 0x44} // Win + D
	case protocol.GestureActionSwitchApp:
		keys = []uint16{0xA4, 0x09} // Alt + Tab
	case protocol.GestureActionSpacePrev:
		keys = []uint16{0xA2, 0x5B, 0x25} // Ctrl + Win + Left
	case protocol.GestureActionSpaceNext:
		keys = []uint16{0xA2, 0x5B, 0x27} // Ctrl + Win + Right
	default:
		return nil
	}
	inputs := make([]winInput, 0, len(keys)*2)
	appendKey := func(vk uint16, flags uint32) {
		one := winInput{kind: 1}
		*(*keyboardInput)(unsafe.Pointer(&one.mouse)) = keyboardInput{vk: vk, flags: flags, extra: inputMark}
		inputs = append(inputs, one)
	}
	for _, vk := range keys {
		flags := uint32(0)
		if vk == 0x25 || vk == 0x27 || vk == 0x5B {
			flags |= 0x0001 // KEYEVENTF_EXTENDEDKEY
		}
		appendKey(vk, flags)
	}
	for i := len(keys) - 1; i >= 0; i-- {
		vk := keys[i]
		flags := uint32(0x0002) // KEYEVENTF_KEYUP
		if vk == 0x25 || vk == 0x27 || vk == 0x5B {
			flags |= 0x0001
		}
		appendKey(vk, flags)
	}
	res, _, err := sendInput.Call(uintptr(len(inputs)), uintptr(unsafe.Pointer(&inputs[0])), unsafe.Sizeof(inputs[0]))
	if int(res) != len(inputs) {
		return winError("inject gesture chord", err)
	}
	return nil
}
