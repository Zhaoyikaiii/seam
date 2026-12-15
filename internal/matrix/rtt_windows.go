// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"syscall"
	"time"
	"unsafe"
)

// The Windows Go monotonic clock can give the same value for a full LAN
// round trip. Use the performance counter without changing timer resolution.
var (
	perfCounter   = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryPerformanceCounter")
	perfFrequency = func() int64 {
		var hz int64
		syscall.NewLazyDLL("kernel32.dll").NewProc("QueryPerformanceFrequency").Call(uintptr(unsafe.Pointer(&hz)))
		return hz
	}()
)

func probeTime() time.Duration {
	var ticks int64
	perfCounter.Call(uintptr(unsafe.Pointer(&ticks)))
	// Separate whole seconds before converting ticks to avoid overflow.
	return time.Duration(ticks/perfFrequency)*time.Second +
		time.Duration(ticks%perfFrequency)*time.Second/time.Duration(perfFrequency)
}
