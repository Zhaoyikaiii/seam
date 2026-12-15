// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"math"
	"sync"
	"time"

	"deskflow-go/internal/protocol"
)

// TouchContact represents one active finger on a touchpad in normalized [0..1]
// coordinates where (0,0) is top-left and (1,1) is bottom-right.
type TouchContact struct {
	ID uint32
	X  float64
	Y  float64
}

// GestureRecognizer converts raw multi-touch contact frames (from Windows
// Precision Touchpad Raw Input or macOS MultitouchSupport) into discrete
// 3-finger and 4-finger directional swipe gestures.
type GestureRecognizer struct {
	mu           sync.Mutex
	active       bool
	fired        bool
	fingerCount  int
	startX       float64
	startY       float64
	startTime    time.Time
	lastFireTime time.Time
}

const (
	gestureThresholdX = 0.095 // ~9.5% of touchpad width
	gestureThresholdY = 0.080 // ~8.0% of touchpad height
	gestureAxisRatio  = 1.25  // dominant axis must exceed secondary axis by 25%
	gestureSettleTime = 25 * time.Millisecond
	gestureCooldown   = 260 * time.Millisecond
)

// Feed processes a snapshot of currently touching contacts and returns a
// protocol.GestureSwipe* code when a crisp 3- or 4-finger swipe is recognized,
// or 0 otherwise.
func (g *GestureRecognizer) Feed(contacts []TouchContact, now time.Time) uint16 {
	g.mu.Lock()
	defer g.mu.Unlock()

	n := len(contacts)
	if n < 3 {
		g.active = false
		g.fired = false
		g.fingerCount = 0
		return 0
	}

	var sumX, sumY float64
	for _, c := range contacts {
		sumX += c.X
		sumY += c.Y
	}
	cx := sumX / float64(n)
	cy := sumY / float64(n)

	if !g.active {
		g.active = true
		g.fired = false
		g.fingerCount = n
		g.startX = cx
		g.startY = cy
		g.startTime = now
		return 0
	}

	if g.fired {
		return 0
	}

	// If a 4th finger lands right after 3 fingers (within settle window),
	// upgrade the gesture count and re-anchor centroid cleanly.
	if n > g.fingerCount && now.Sub(g.startTime) <= 90*time.Millisecond {
		g.fingerCount = n
		g.startX = cx
		g.startY = cy
		return 0
	}

	if now.Sub(g.startTime) < gestureSettleTime {
		return 0
	}
	if !g.lastFireTime.IsZero() && now.Sub(g.lastFireTime) < gestureCooldown {
		return 0
	}

	dx := cx - g.startX
	dy := cy - g.startY
	absX := math.Abs(dx)
	absY := math.Abs(dy)

	four := g.fingerCount >= 4
	if absY >= gestureThresholdY && absY >= absX*gestureAxisRatio {
		g.fired = true
		g.lastFireTime = now
		if dy < 0 {
			if four {
				return protocol.GestureSwipeUp4
			}
			return protocol.GestureSwipeUp3
		}
		if four {
			return protocol.GestureSwipeDown4
		}
		return protocol.GestureSwipeDown3
	}
	if absX >= gestureThresholdX && absX >= absY*gestureAxisRatio {
		g.fired = true
		g.lastFireTime = now
		if dx < 0 {
			if four {
				return protocol.GestureSwipeLeft4
			}
			return protocol.GestureSwipeLeft3
		}
		if four {
			return protocol.GestureSwipeRight4
		}
		return protocol.GestureSwipeRight3
	}
	return 0
}
