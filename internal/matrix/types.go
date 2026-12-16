// SPDX-License-Identifier: GPL-2.0-only

// Package matrix implements bidirectional, multi-channel peripheral routing
// (pointer, keyboard, and audio) across paired desktops.
package matrix

import (
	"slices"

	"seam/internal/share"
)

const (
	RouteAny    = "any"
	RouteEdge   = "edge"
	RouteFollow = "follow"
	RouteOff    = "off"
)

type PointerRoute struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type KeyboardRoute struct {
	Source string `json:"source"`
	Target string `json:"target"`
}

type AudioRoute struct {
	Enabled    bool     `json:"enabled"`
	Sources    []string `json:"sources"`
	Target     string   `json:"target"`
	MuteSource bool     `json:"muteSource"`
}

// GestureConfig maps multi-touch touchpad swipes to cross-OS semantic actions
// (e.g. macOS Mission Control <-> Windows Task View / App Switcher).
type GestureConfig struct {
	Enabled     bool   `json:"enabled"`
	HandleLocal bool   `json:"handleLocal"`
	SwipeUp3    string `json:"swipeUp3"`
	SwipeDown3  string `json:"swipeDown3"`
	SwipeLeft3  string `json:"swipeLeft3"`
	SwipeRight3 string `json:"swipeRight3"`
}

// DefaultGestures returns practical cross-OS 3-finger gesture defaults.
func DefaultGestures() GestureConfig {
	return GestureConfig{
		Enabled:     true,
		HandleLocal: false,
		SwipeUp3:    "mission_control",
		SwipeDown3:  "show_desktop",
		SwipeLeft3:  "space_next",
		SwipeRight3: "space_prev",
	}
}

type RoutingState struct {
	Pointer  PointerRoute  `json:"pointer"`
	Keyboard KeyboardRoute `json:"keyboard"`
	Audio    AudioRoute    `json:"audio"`
	Gestures GestureConfig `json:"gestures"`
	PresetID string        `json:"presetId"`
	Revision uint64        `json:"revision"`
}

type Preset struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Shortcut string        `json:"shortcut"`
	Pointer  PointerRoute  `json:"pointer"`
	Keyboard KeyboardRoute `json:"keyboard"`
	Audio    AudioRoute    `json:"audio"`
}

type LayoutPreset struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Layout share.Layout `json:"layout"`
}

type PeerInfo struct {
	Microphone   string  `json:"microphone"`
	MicOutput    string  `json:"micOutput"`
	MicEnabled   bool    `json:"micEnabled"`
	WinKeys      bool    `json:"winKeys"`
	Name         string  `json:"name"`
	RTTMillis    float64 `json:"rttMs"`
	OS           string  `json:"os"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	AudioCapture bool    `json:"audioCapture"`
	AudioRender  bool    `json:"audioRender"`
	Connected    bool    `json:"connected"`
	Stalled      bool    `json:"stalled,omitempty"`
	TimedOut     bool    `json:"-"`
}

type AudioMetrics struct {
	Active    bool    `json:"active"`
	Capturing bool    `json:"capturing"`
	Rendering bool    `json:"rendering"`
	Level     float32 `json:"level"`
	Note      string  `json:"note"`
}

type Snapshot struct {
	LocalName      string              `json:"localName"`
	Routing        RoutingState        `json:"routing"`
	Layout         share.Layout        `json:"layout"`
	ActiveLayoutID string              `json:"activeLayoutId"`
	PointerFocus   string              `json:"pointerFocus"`
	ActivePointer  string              `json:"activePointer"`
	KeyboardFocus  string              `json:"keyboardFocus"`
	Peers          map[string]PeerInfo `json:"peers"`
	Audio          AudioMetrics        `json:"audio"`
	Microphone     MicrophoneStatus    `json:"microphone"`
	Leader         LeaderState         `json:"leader"`
}

func (r RoutingState) Clone() RoutingState {
	out := r
	out.Audio.Sources = slices.Clone(r.Audio.Sources)
	return out
}

func (p Preset) Clone() Preset {
	out := p
	out.Audio.Sources = slices.Clone(p.Audio.Sources)
	return out
}

func CloneLayout(l share.Layout) share.Layout {
	screens := make(map[string]share.Cell, len(l.Screens))
	for k, v := range l.Screens {
		screens[k] = v
	}
	var rects map[string]share.ScreenRect
	if len(l.Rects) > 0 {
		rects = make(map[string]share.ScreenRect, len(l.Rects))
		for k, v := range l.Rects {
			rects[k] = v
		}
	}
	return share.Layout{Primary: l.Primary, Screens: screens, Rects: rects}
}

func (lp LayoutPreset) Clone() LayoutPreset {
	return LayoutPreset{
		ID:     lp.ID,
		Name:   lp.Name,
		Layout: CloneLayout(lp.Layout),
	}
}

// DefaultLayoutPresets creates common relative monitor arrangements (right, left, below).
// When no remote device exists yet, returns an empty slice instead of fabricating a placeholder.
func DefaultLayoutPresets(localName, remoteName string) []LayoutPreset {
	if remoteName == "" {
		return []LayoutPreset{}
	}
	return []LayoutPreset{
		{
			ID:   "layout-right",
			Name: remoteName + " 在右侧",
			Layout: share.Layout{
				Primary: localName,
				Screens: map[string]share.Cell{
					localName:  {Column: 0, Row: 0},
					remoteName: {Column: 1, Row: 0},
				},
			},
		},
		{
			ID:   "layout-left",
			Name: remoteName + " 在左侧",
			Layout: share.Layout{
				Primary: localName,
				Screens: map[string]share.Cell{
					localName:  {Column: 0, Row: 0},
					remoteName: {Column: -1, Row: 0},
				},
			},
		},
		{
			ID:   "layout-bottom",
			Name: remoteName + " 在下方",
			Layout: share.Layout{
				Primary: localName,
				Screens: map[string]share.Cell{
					localName:  {Column: 0, Row: 0},
					remoteName: {Column: 0, Row: 1},
				},
			},
		},
	}
}

// DefaultRouting builds an intuitive initial routing state:
// pointer crosses edges freely, keyboard follows pointer, audio converges to local speakers.
func DefaultRouting(localName, remoteName string) RoutingState {
	sources := []string{}
	if remoteName != "" {
		sources = []string{remoteName}
	}
	return RoutingState{
		Pointer:  PointerRoute{Source: RouteAny, Target: RouteEdge},
		Keyboard: KeyboardRoute{Source: RouteAny, Target: RouteFollow},
		Audio: AudioRoute{
			Enabled:    true,
			Sources:    sources,
			Target:     localName,
			MuteSource: true,
		},
		Gestures: DefaultGestures(),
		PresetID: "hybrid",
		Revision: 1,
	}
}

// DefaultPresets creates practical presets built around edge-crossing pointer,
// any-keyboard follow, and one-click audio convergence.
func DefaultPresets(localName, remoteName string) []Preset {
	if remoteName == "" {
		return []Preset{
			{
				ID:       "hybrid",
				Name:     "全局协作",
				Shortcut: "Ctrl+Alt+1",
				Pointer:  PointerRoute{Source: RouteAny, Target: RouteEdge},
				Keyboard: KeyboardRoute{Source: RouteAny, Target: RouteFollow},
				Audio: AudioRoute{
					Enabled:    true,
					Sources:    []string{},
					Target:     localName,
					MuteSource: true,
				},
			},
		}
	}
	return []Preset{
		{
			ID:       "hybrid",
			Name:     "全局协作",
			Shortcut: "Ctrl+Alt+1",
			Pointer:  PointerRoute{Source: RouteAny, Target: RouteEdge},
			Keyboard: KeyboardRoute{Source: RouteAny, Target: RouteFollow},
			Audio: AudioRoute{
				Enabled:    true,
				Sources:    []string{remoteName},
				Target:     localName,
				MuteSource: true,
			},
		},
		{
			ID:       "remote-ptr",
			Name:     "远程指针主导",
			Shortcut: "Ctrl+Alt+2",
			Pointer:  PointerRoute{Source: remoteName, Target: RouteEdge},
			Keyboard: KeyboardRoute{Source: RouteAny, Target: RouteFollow},
			Audio: AudioRoute{
				Enabled:    true,
				Sources:    []string{remoteName},
				Target:     localName,
				MuteSource: true,
			},
		},
		{
			ID:       "audio-remote",
			Name:     "声音切到远程",
			Shortcut: "Ctrl+Alt+3",
			Pointer:  PointerRoute{Source: RouteAny, Target: RouteEdge},
			Keyboard: KeyboardRoute{Source: RouteAny, Target: RouteFollow},
			Audio: AudioRoute{
				Enabled:    true,
				Sources:    []string{localName},
				Target:     remoteName,
				MuteSource: true,
			},
		},
	}
}

// FirstRemote returns the first non-primary screen name from a layout, if any.
func FirstRemote(layout share.Layout, localName string) string {
	names := make([]string, 0, len(layout.Screens))
	for name := range layout.Screens {
		if name != localName {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	if len(names) > 0 {
		return names[0]
	}
	return ""
}
