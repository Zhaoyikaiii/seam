//go:build !windows

// SPDX-License-Identifier: GPL-2.0-only

package matrix

import "time"

var probeStart = time.Now()

func probeTime() time.Duration { return time.Since(probeStart) }
