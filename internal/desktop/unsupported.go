//go:build !windows && !linux

// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"fmt"
	"runtime"
)

func Open(bool) (Desktop, error) {
	return nil, fmt.Errorf("desktop input backend unavailable on %s", runtime.GOOS)
}
