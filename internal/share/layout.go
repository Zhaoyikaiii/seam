// SPDX-License-Identifier: GPL-2.0-only

package share

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"deskflow-go/internal/protocol"
)

type Cell struct {
	Column int `json:"column"`
	Row    int `json:"row"`
}

type Layout struct {
	Primary string          `json:"primary"`
	Screens map[string]Cell `json:"screens"`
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
	if len(l.Screens) < 2 || len(l.Screens) > 32 {
		return errors.New("layout must contain 2 to 32 screens")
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
	return nil
}
