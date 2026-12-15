// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"testing"
	"time"

	"deskflow-go/internal/protocol"
)

func TestGestureRecognizerThreeAndFourFingerSwipes(t *testing.T) {
	var r GestureRecognizer
	t0 := time.Now()

	// 2 fingers must not trigger.
	if g := r.Feed([]TouchContact{{1, 0.4, 0.6}, {2, 0.5, 0.6}}, t0); g != 0 {
		t.Fatalf("2 fingers should not fire, got %d", g)
	}

	// 3 fingers land and swipe UP (dy = -0.12).
	if g := r.Feed([]TouchContact{{1, 0.4, 0.6}, {2, 0.5, 0.6}, {3, 0.6, 0.6}}, t0); g != 0 {
		t.Fatalf("initial landing should not fire, got %d", g)
	}
	got := r.Feed([]TouchContact{{1, 0.4, 0.48}, {2, 0.5, 0.48}, {3, 0.6, 0.48}}, t0.Add(50*time.Millisecond))
	if got != protocol.GestureSwipeUp3 {
		t.Fatalf("expected GestureSwipeUp3, got %d", got)
	}

	// Continued motion without lifting must NOT double-fire.
	if g := r.Feed([]TouchContact{{1, 0.4, 0.30}, {2, 0.5, 0.30}, {3, 0.6, 0.30}}, t0.Add(90*time.Millisecond)); g != 0 {
		t.Fatalf("should not double-fire before lift, got %d", g)
	}

	// Lift fingers -> reset.
	r.Feed(nil, t0.Add(120*time.Millisecond))

	// 4 fingers land (3 then 4th within 20ms) and swipe RIGHT.
	t1 := t0.Add(500 * time.Millisecond)
	r.Feed([]TouchContact{{1, 0.3, 0.5}, {2, 0.4, 0.5}, {3, 0.5, 0.5}}, t1)
	r.Feed([]TouchContact{{1, 0.3, 0.5}, {2, 0.4, 0.5}, {3, 0.5, 0.5}, {4, 0.6, 0.5}}, t1.Add(20*time.Millisecond))
	got4 := r.Feed([]TouchContact{{1, 0.44, 0.5}, {2, 0.54, 0.5}, {3, 0.64, 0.5}, {4, 0.74, 0.5}}, t1.Add(80*time.Millisecond))
	if got4 != protocol.GestureSwipeRight4 {
		t.Fatalf("expected GestureSwipeRight4, got %d", got4)
	}
}
