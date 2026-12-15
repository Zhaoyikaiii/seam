// SPDX-License-Identifier: GPL-2.0-only

package share

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"deskflow-go/internal/protocol"
)

const (
	DefaultScreenWidth  = 1920
	DefaultScreenHeight = 1080
)

type Cell struct {
	Column int `json:"column"`
	Row    int `json:"row"`
}

// ScreenRect represents a screen's proportional position and dimensions on the
// shared virtual layout canvas (in virtual pixels, with primary anchored at 0,0).
type ScreenRect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

func (r ScreenRect) Valid() bool {
	return r.W > 0 && r.H > 0 && r.W <= 65536 && r.H <= 65536 &&
		r.X >= -200000 && r.X <= 200000 && r.Y >= -200000 && r.Y <= 200000
}

func (r ScreenRect) Overlaps(other ScreenRect) bool {
	return r.X < other.X+other.W && other.X < r.X+r.W &&
		r.Y < other.Y+other.H && other.Y < r.Y+r.H
}

// TouchingSide reports which edge of r touches other with positive shared length.
// Returns 0=left, 1=right, 2=top, 3=bottom, or -1 if they do not share an edge.
func (r ScreenRect) TouchingSide(other ScreenRect) int {
	overlapY := min(r.Y+r.H, other.Y+other.H) - max(r.Y, other.Y)
	if overlapY > 0 {
		if other.X+other.W == r.X {
			return 0 // other is to the left of r
		}
		if r.X+r.W == other.X {
			return 1 // other is to the right of r
		}
	}
	overlapX := min(r.X+r.W, other.X+other.W) - max(r.X, other.X)
	if overlapX > 0 {
		if other.Y+other.H == r.Y {
			return 2 // other is above r
		}
		if r.Y+r.H == other.Y {
			return 3 // other is below r
		}
	}
	return -1
}

type Layout struct {
	Primary string                `json:"primary"`
	Screens map[string]Cell       `json:"screens"`
	Rects   map[string]ScreenRect `json:"rects,omitempty"`
}

var directions = [...]Cell{{-1, 0}, {1, 0}, {0, -1}, {0, 1}}

func ValidName(name string) bool {
	return name != "" && utf8.ValidString(name) && len(name) <= protocol.MaxName &&
		strings.TrimSpace(name) == name && strings.IndexFunc(name, unicode.IsControl) == -1
}

func LoadLayout(path string) (Layout, error) {
	file, err := os.Open(path)
	if err != nil {
		return Layout{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	if err != nil {
		return Layout{}, err
	}
	if len(data) > 64<<10 {
		return Layout{}, errors.New("layout exceeds 64 KiB")
	}
	var layout Layout
	body := json.NewDecoder(strings.NewReader(string(data)))
	body.DisallowUnknownFields()
	if err := body.Decode(&layout); err != nil {
		return Layout{}, err
	}
	if err := body.Decode(new(any)); err != io.EOF {
		return Layout{}, errors.New("extra data after layout")
	}
	return layout, layout.Validate()
}

func (l Layout) Validate() error {
	if len(l.Screens) < 1 || len(l.Screens) > 32 {
		return errors.New("layout must contain 1 to 32 screens")
	}
	primary, ok := l.Screens[l.Primary]
	if !ok {
		return errors.New("primary screen is missing from screens")
	}
	names := make(map[Cell]string, len(l.Screens))
	for name, cell := range l.Screens {
		if !ValidName(name) || cell.Column < -128 || cell.Column > 128 || cell.Row < -128 || cell.Row > 128 {
			return fmt.Errorf("invalid screen name or grid position for %q", name)
		}
		if other, exists := names[cell]; exists {
			return fmt.Errorf("screens %q and %q occupy the same grid position", name, other)
		}
		names[cell] = name
	}
	queue := []Cell{primary}
	seen := map[Cell]bool{primary: true}
	for len(queue) > 0 {
		cell := queue[0]
		queue = queue[1:]
		for _, step := range directions {
			next := Cell{cell.Column + step.Column, cell.Row + step.Row}
			if names[next] != "" && !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	if len(seen) != len(l.Screens) {
		return errors.New("every screen must be reachable from primary through adjacent grid cells")
	}
	if len(l.Rects) > 0 {
		for name, r := range l.Rects {
			if _, exists := l.Screens[name]; !exists {
				return fmt.Errorf("rect specified for unknown screen %q", name)
			}
			if !r.Valid() {
				return fmt.Errorf("invalid screen rect for %q", name)
			}
		}
		rectNames := make([]string, 0, len(l.Rects))
		for name := range l.Rects {
			rectNames = append(rectNames, name)
		}
		for i := 0; i < len(rectNames); i++ {
			for j := i + 1; j < len(rectNames); j++ {
				a, b := l.Rects[rectNames[i]], l.Rects[rectNames[j]]
				if a.Overlaps(b) {
					return fmt.Errorf("screens %q and %q overlap on canvas", rectNames[i], rectNames[j])
				}
			}
		}
		if len(l.Rects) == len(l.Screens) {
			if _, ok := l.Rects[l.Primary]; !ok {
				return errors.New("primary screen is missing from rects")
			}
			q := []string{l.Primary}
			vis := map[string]bool{l.Primary: true}
			for len(q) > 0 {
				cur := q[0]
				q = q[1:]
				cr := l.Rects[cur]
				for name, other := range l.Rects {
					if !vis[name] && cr.TouchingSide(other) >= 0 {
						vis[name] = true
						q = append(q, name)
					}
				}
			}
			if len(vis) != len(l.Rects) {
				return errors.New("every screen must touch an adjacent edge from primary")
			}
		}
	}
	return nil
}

// HasCompleteRects reports whether every screen in the layout has a valid ScreenRect.
func (l Layout) HasCompleteRects() bool {
	if len(l.Screens) < 1 || len(l.Rects) != len(l.Screens) {
		return false
	}
	for name := range l.Screens {
		r, ok := l.Rects[name]
		if !ok || !r.Valid() {
			return false
		}
	}
	return true
}

func sizeFor(name string, sizes map[string][2]int, fallback ScreenRect) (int, int) {
	if sizes != nil {
		if s, ok := sizes[name]; ok && s[0] > 0 && s[1] > 0 {
			return s[0], s[1]
		}
	}
	if fallback.W > 0 && fallback.H > 0 {
		return fallback.W, fallback.H
	}
	return DefaultScreenWidth, DefaultScreenHeight
}

// ResolveRects returns a complete, connected, non-overlapping ScreenRect map for all
// screens in l. When l.Rects is already complete, its exact edges and alignment offsets
// are preserved (and resized cleanly if live sizes differ). Otherwise, rects are derived
// from the coarse grid cells centered along each shared edge.
func (l Layout) ResolveRects(sizes map[string][2]int) map[string]ScreenRect {
	if len(l.Screens) == 0 {
		return nil
	}
	if l.HasCompleteRects() {
		return resizeConnectedRects(l.Primary, l.Rects, sizes)
	}
	out := make(map[string]ScreenRect, len(l.Screens))
	byCell := make(map[Cell]string, len(l.Screens))
	for name, cell := range l.Screens {
		byCell[cell] = name
	}
	pw, ph := sizeFor(l.Primary, sizes, l.Rects[l.Primary])
	out[l.Primary] = ScreenRect{X: 0, Y: 0, W: pw, H: ph}
	queue := []string{l.Primary}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		cell := l.Screens[cur]
		cr := out[cur]
		for _, step := range directions {
			neighbor := byCell[Cell{Column: cell.Column + step.Column, Row: cell.Row + step.Row}]
			if neighbor == "" {
				continue
			}
			if _, placed := out[neighbor]; placed {
				continue
			}
			nw, nh := sizeFor(neighbor, sizes, l.Rects[neighbor])
			var nr ScreenRect
			switch {
			case step.Column > 0:
				nr = ScreenRect{X: cr.X + cr.W, Y: cr.Y + (cr.H-nh)/2, W: nw, H: nh}
			case step.Column < 0:
				nr = ScreenRect{X: cr.X - nw, Y: cr.Y + (cr.H-nh)/2, W: nw, H: nh}
			case step.Row < 0:
				nr = ScreenRect{X: cr.X + (cr.W-nw)/2, Y: cr.Y - nh, W: nw, H: nh}
			default:
				nr = ScreenRect{X: cr.X + (cr.W-nw)/2, Y: cr.Y + cr.H, W: nw, H: nh}
			}
			out[neighbor] = nr
			queue = append(queue, neighbor)
		}
	}
	return out
}

func resizeConnectedRects(primary string, existing map[string]ScreenRect, sizes map[string][2]int) map[string]ScreenRect {
	out := make(map[string]ScreenRect, len(existing))
	oldP := existing[primary]
	pw, ph := sizeFor(primary, sizes, oldP)
	out[primary] = ScreenRect{X: 0, Y: 0, W: pw, H: ph}
	queue := []string{primary}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		oldParent := existing[cur]
		newParent := out[cur]
		for name, oldChild := range existing {
			if _, placed := out[name]; placed {
				continue
			}
			side := oldParent.TouchingSide(oldChild)
			if side < 0 {
				continue
			}
			cw, ch := sizeFor(name, sizes, oldChild)
			var nc ScreenRect
			switch side {
			case 0: // child on left of parent
				y := preserveAlign(oldParent.Y, oldParent.H, oldChild.Y, oldChild.H, newParent.Y, newParent.H, ch)
				nc = ScreenRect{X: newParent.X - cw, Y: y, W: cw, H: ch}
			case 1: // child on right of parent
				y := preserveAlign(oldParent.Y, oldParent.H, oldChild.Y, oldChild.H, newParent.Y, newParent.H, ch)
				nc = ScreenRect{X: newParent.X + newParent.W, Y: y, W: cw, H: ch}
			case 2: // child above parent
				x := preserveAlign(oldParent.X, oldParent.W, oldChild.X, oldChild.W, newParent.X, newParent.W, cw)
				nc = ScreenRect{X: x, Y: newParent.Y - ch, W: cw, H: ch}
			case 3: // child below parent
				x := preserveAlign(oldParent.X, oldParent.W, oldChild.X, oldChild.W, newParent.X, newParent.W, cw)
				nc = ScreenRect{X: x, Y: newParent.Y + newParent.H, W: cw, H: ch}
			}
			out[name] = nc
			queue = append(queue, name)
		}
	}
	// Preserve any remaining screen defensively if graph wasn't fully traversed.
	for name, r := range existing {
		if _, ok := out[name]; !ok {
			cw, ch := sizeFor(name, sizes, r)
			out[name] = ScreenRect{X: r.X, Y: r.Y, W: cw, H: ch}
		}
	}
	return out
}

func preserveAlign(oldPStart, oldPSize, oldCStart, oldCSize, newPStart, newPSize, newCSize int) int {
	if oldPSize == newPSize && oldCSize == newCSize {
		return newPStart + (oldCStart - oldPStart)
	}
	if oldCStart == oldPStart {
		return newPStart
	}
	if oldCStart+oldCSize == oldPStart+oldPSize {
		return newPStart + newPSize - newCSize
	}
	oldPCenter := float64(oldPStart) + float64(oldPSize)/2
	oldCCenter := float64(oldCStart) + float64(oldCSize)/2
	if math.Abs(oldCCenter-oldPCenter) <= 2 {
		return newPStart + (newPSize-newCSize)/2
	}
	ratio := (oldCCenter - float64(oldPStart)) / float64(max(1, oldPSize))
	pos := newPStart + int(math.Round(ratio*float64(newPSize))) - newCSize/2
	minOverlap := min(min(newPSize, newCSize), 100)
	lo := newPStart - newCSize + minOverlap
	hi := newPStart + newPSize - minOverlap
	if pos < lo {
		pos = lo
	}
	if pos > hi {
		pos = hi
	}
	return pos
}
