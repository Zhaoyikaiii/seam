// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"deskflow-go/internal/matrix"
	"deskflow-go/internal/share"
	"deskflow-go/internal/transport"
)

type Config struct {
	Mode           string                `json:"mode"`
	Layout         share.Layout          `json:"layout"`
	LayoutPresets  []matrix.LayoutPreset `json:"layoutPresets"`
	ActiveLayoutID string                `json:"activeLayoutId"`
	Listen         string                `json:"listen"`
	Server         string              `json:"server"`
	Name           string              `json:"name"`
	TrustedClients string              `json:"trustedClients"`
	TrustedServer  string              `json:"trustedServer"`
	TrustedPeers   map[string]string   `json:"trustedPeers"` // lowercase sha256 -> device name
	Clipboard      bool                `json:"clipboard"`
	Routing        matrix.RoutingState `json:"routing"`
	Presets        []matrix.Preset     `json:"presets"`
	Keymap         matrix.Keymap       `json:"keymap"`
	PanelShortcut  string              `json:"panelShortcut"`
}

func (cfg *Config) localName() string {
	if strings.TrimSpace(cfg.Layout.Primary) != "" {
		return strings.TrimSpace(cfg.Layout.Primary)
	}
	if strings.TrimSpace(cfg.Name) != "" {
		return strings.TrimSpace(cfg.Name)
	}
	return "main"
}

func (cfg *Config) isTrustedFingerprint(fp string) bool {
	fp = strings.ToLower(strings.TrimSpace(fp))
	if fp == "" {
		return false
	}
	if cfg.TrustedPeers != nil {
		if _, ok := cfg.TrustedPeers[fp]; ok {
			return true
		}
	}
	for _, raw := range []string{cfg.TrustedClients, cfg.TrustedServer} {
		for _, item := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' }) {
			clean := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(item), ":", ""))
			if clean == fp {
				return true
			}
		}
	}
	return false
}

func (cfg *Config) trustPeer(fp, name string) {
	fp = strings.ToLower(strings.TrimSpace(fp))
	if fp == "" {
		return
	}
	if cfg.TrustedPeers == nil {
		cfg.TrustedPeers = make(map[string]string)
	}
	cfg.TrustedPeers[fp] = name
}

func (cfg *Config) ensureScreenInLayout(name string) bool {
	name = strings.TrimSpace(name)
	if !share.ValidName(name) || name == cfg.Layout.Primary {
		return false
	}
	if _, exists := cfg.Layout.Screens[name]; exists {
		return false
	}
	// Replace unused placeholder "macbook" or "laptop" if we only had 2 screens and it's not connected?
	// Safer: place adjacent to primary (preferring right, then left, up, down).
	occupied := make(map[share.Cell]bool, len(cfg.Layout.Screens))
	for _, cell := range cfg.Layout.Screens {
		occupied[cell] = true
	}
	origin := cfg.Layout.Screens[cfg.Layout.Primary]
	dirs := []share.Cell{{Column: 1}, {Column: -1}, {Row: -1}, {Row: 1}}
	for radius := 1; radius <= 8; radius++ {
		for _, d := range dirs {
			candidate := share.Cell{Column: origin.Column + d.Column*radius, Row: origin.Row + d.Row*radius}
			if !occupied[candidate] {
				if cfg.Layout.Screens == nil {
					cfg.Layout.Screens = make(map[string]share.Cell)
				}
				cfg.Layout.Screens[name] = candidate
				if len(cfg.Layout.Rects) > 0 {
					sizes := make(map[string][2]int, len(cfg.Layout.Rects))
					for k, r := range cfg.Layout.Rects {
						sizes[k] = [2]int{r.W, r.H}
					}
					cfg.Layout.Rects = nil
					cfg.Layout.Rects = cfg.Layout.ResolveRects(sizes)
				}
				return true
			}
		}
	}
	return false
}

func (cfg *Config) clean() error {
	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.Listen = strings.TrimSpace(cfg.Listen)
	if cfg.Listen == "" {
		cfg.Listen = ":24800"
	}
	cfg.Server = strings.TrimSpace(cfg.Server)
	pins := strings.FieldsFunc(cfg.TrustedClients, func(r rune) bool { return r == ',' || r == '\n' })
	for i := range pins {
		pins[i] = strings.TrimSpace(pins[i])
	}
	cfg.TrustedClients = strings.Join(pins, ",")
	cfg.TrustedServer = strings.TrimSpace(cfg.TrustedServer)
	if cfg.Mode != "host" && cfg.Mode != "client" {
		cfg.Mode = "host"
	}
	if cfg.TrustedPeers == nil {
		cfg.TrustedPeers = make(map[string]string)
	} else {
		cleaned := make(map[string]string, len(cfg.TrustedPeers))
		for k, v := range cfg.TrustedPeers {
			ck := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(k), ":", ""))
			if ck != "" {
				cleaned[ck] = strings.TrimSpace(v)
			}
		}
		cfg.TrustedPeers = cleaned
	}
	if err := cfg.Layout.Validate(); err != nil {
		return err
	}
	local := cfg.localName()
	if cfg.Name == "" {
		cfg.Name = local
	}
	remote := matrix.FirstRemote(cfg.Layout, local)
	if cfg.Routing.Pointer.Target == "" {
		cfg.Routing = matrix.DefaultRouting(local, remote)
	}
	if cfg.Routing.Pointer.Source == "" {
		cfg.Routing.Pointer.Source = matrix.RouteAny
	}
	if cfg.Routing.Keyboard.Source == "" {
		cfg.Routing.Keyboard.Source = matrix.RouteAny
	}
	if cfg.Routing.Keyboard.Target == "" {
		cfg.Routing.Keyboard.Target = matrix.RouteFollow
	}
	if cfg.Routing.Audio.Sources == nil {
		cfg.Routing.Audio.Sources = []string{}
	}
	if len(cfg.Presets) == 0 {
		cfg.Presets = matrix.DefaultPresets(local, remote)
	}
	for i := range cfg.Presets {
		if cfg.Presets[i].Audio.Sources == nil {
			cfg.Presets[i].Audio.Sources = []string{}
		}
	}
	if (cfg.Keymap.Leader == "" && len(cfg.Keymap.Bindings) == 0) || matrix.IsLegacyDefaultKeymap(cfg.Keymap) {
		cfg.Keymap = matrix.DefaultKeymap(local, remote)
	} else {
		cfg.Keymap.Clean()
	}
	if len(cfg.LayoutPresets) == 0 {
		cfg.LayoutPresets = matrix.DefaultLayoutPresets(local, remote)
		cfg.ActiveLayoutID = cfg.LayoutPresets[0].ID
	}
	cfg.PanelShortcut = matrix.NormalizeChord(cfg.PanelShortcut)
	if cfg.PanelShortcut == "" {
		cfg.PanelShortcut = matrix.DefaultPanelShortcut()
	}
	return nil
}

func (cfg Config) clone() Config {
	out := cfg
	out.Layout = matrix.CloneLayout(cfg.Layout)
	out.LayoutPresets = cloneLayoutPresets(cfg.LayoutPresets)
	out.TrustedPeers = maps.Clone(cfg.TrustedPeers)
	out.Routing = cfg.Routing.Clone()
	out.Presets = clonePresets(cfg.Presets)
	out.Keymap = cfg.Keymap.Clone()
	return out
}

func loadConfig(dir string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		name, _ := os.Hostname()
		name = strings.ToLower(strings.TrimSpace(name))
		if !share.ValidName(name) || name == "macbook" {
			name = "windows"
		}
		layout := share.Layout{Primary: name, Screens: map[string]share.Cell{name: {}, "macbook": {Column: 1}}}
		layoutPresets := matrix.DefaultLayoutPresets(name, "macbook")
		cfg := Config{
			Mode:           "host",
			Name:           name,
			Listen:         ":24800",
			Clipboard:      true,
			Layout:         layout,
			LayoutPresets:  layoutPresets,
			ActiveLayoutID: layoutPresets[0].ID,
			TrustedPeers:   make(map[string]string),
			Routing:        matrix.DefaultRouting(name, "macbook"),
			Presets:        matrix.DefaultPresets(name, "macbook"),
			Keymap:         matrix.DefaultKeymap(name, "macbook"),
			PanelShortcut:  matrix.DefaultPanelShortcut(),
		}
		return cfg, nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("读取桌面设置: %w", err)
	}
	return cfg, cfg.clean()
}

func saveConfig(dir string, cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(append(data, '\n'))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "settings.json"))
}

func identity(dir, name string) (string, string, string, error) {
	cert, key := filepath.Join(dir, "identity.pem"), filepath.Join(dir, "identity.key")
	_, certErr := os.Stat(cert)
	_, keyErr := os.Stat(key)
	if errors.Is(certErr, os.ErrNotExist) && errors.Is(keyErr, os.ErrNotExist) {
		if err := transport.Generate(cert, key, name); err != nil {
			return "", "", "", err
		}
	} else if certErr != nil || keyErr != nil {
		return "", "", "", errors.Join(certErr, keyErr)
	}
	pin, err := transport.Fingerprint(cert)
	return cert, key, strings.ToLower(pin), err
}
