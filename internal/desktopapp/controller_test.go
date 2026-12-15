// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"seam/internal/desktop"
	"seam/internal/matrix"
	"seam/internal/protocol"
	"seam/internal/share"
)

type stubDesktop struct{ bounds protocol.Rect }

func (s *stubDesktop) Bounds() protocol.Rect { return s.bounds }
func (s *stubDesktop) Capture(ctx context.Context, _ func(protocol.Event) desktop.Decision) error {
	<-ctx.Done()
	return nil
}
func (s *stubDesktop) Wake()                          {}
func (s *stubDesktop) Inject(protocol.Event) error    { return nil }
func (s *stubDesktop) ReadClipboard() (string, error) { return "", nil }
func (s *stubDesktop) WriteClipboard(string) error    { return nil }
func (s *stubDesktop) Close()                         {}

func TestMacShortcutsPersistIndependentlyOfBindings(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadConfig(dir)
	if err != nil || cfg.Keymap.MacShortcuts.Enabled {
		t.Fatalf("initial keymap %+v: %v", cfg.Keymap, err)
	}
	c := &Controller{dir: dir, config: cfg}
	want := desktop.MacShortcuts{Enabled: true, WinTap: desktop.WinTapMissionControl}
	if _, err := c.SaveKeymap(matrix.Keymap{MacShortcuts: want}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		got, err := loadConfig(dir)
		if err != nil || got.Keymap.MacShortcuts != want || got.Keymap.Leader == "" {
			t.Fatalf("reloaded keymap %+v: %v", got.Keymap, err)
		}
		if _, err := c.ResetKeymap(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSaveDoesNotDeadlockWithLiveNode(t *testing.T) {
	dir := t.TempDir()
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatalf("loadConfig failed: %v", err)
	}
	if len(cfg.Layout.Screens) != 1 {
		t.Fatalf("expected fresh config to contain only local screen, got %+v", cfg.Layout.Screens)
	}
	if _, hasFake := cfg.Layout.Screens["macbook"]; hasFake {
		t.Fatalf("unexpected fake macbook placeholder in fresh config: %+v", cfg.Layout.Screens)
	}

	c := &Controller{
		dir:    dir,
		config: cfg,
		status: Status{LocalName: cfg.localName(), Layout: matrix.CloneLayout(cfg.Layout)},
	}
	dev := &stubDesktop{bounds: protocol.Rect{W: 3840, H: 2160}}
	c.node = matrix.NewNode(matrix.Options{
		LocalName: cfg.localName(),
		Layout:    cfg.Layout,
		Device:    dev,
		Observer: matrix.Observer{
			OnLayout: c.onLayout,
		},
	})

	done := make(chan error, 1)
	go func() {
		next := cfg.clone()
		next.Layout.Rects = map[string]share.ScreenRect{
			cfg.localName(): {X: 0, Y: 0, W: 3840, H: 2160},
		}
		done <- c.Save(next)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Save returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Controller.Save deadlocked while updating live node layout")
	}
}

func TestStripLegacyPlaceholderMacbookOnLoad(t *testing.T) {
	dir := t.TempDir()
	legacy := Config{
		Mode:   "host",
		Name:   "mypc",
		Listen: ":24800",
		Layout: share.Layout{
			Primary: "mypc",
			Screens: map[string]share.Cell{
				"mypc":    {Column: 0, Row: 0},
				"macbook": {Column: 1, Row: 0},
			},
			Rects: map[string]share.ScreenRect{
				"mypc":    {X: 0, Y: 0, W: 3840, H: 2160},
				"macbook": {X: 3840, Y: 540, W: 1920, H: 1080},
			},
		},
		LayoutPresets:  matrix.DefaultLayoutPresets("mypc", "macbook"),
		ActiveLayoutID: "layout-right",
		TrustedPeers:   map[string]string{},
		Routing:        matrix.DefaultRouting("mypc", "macbook"),
		Presets:        matrix.DefaultPresets("mypc", "macbook"),
		Keymap:         matrix.DefaultKeymap("mypc", "macbook"),
	}
	raw, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadConfig(dir)
	if err != nil {
		t.Fatalf("loadConfig failed: %v", err)
	}
	if len(loaded.Layout.Screens) != 1 || loaded.Layout.Primary != "mypc" {
		t.Fatalf("expected legacy fake macbook to be stripped, got %+v", loaded.Layout.Screens)
	}
	if len(loaded.LayoutPresets) != 0 {
		t.Fatalf("expected legacy macbook layout presets to be cleared, got %+v", loaded.LayoutPresets)
	}
}

func TestLocalNameAfterLayoutSync(t *testing.T) {
	for _, tc := range []struct{ name, primary, want string }{
		{"mac", "windows", "mac"}, {"", "windows", "windows"}, {"", "", "main"},
	} {
		cfg := Config{Name: tc.name, Layout: share.Layout{Primary: tc.primary}}
		if got := cfg.localName(); got != tc.want {
			t.Errorf("name=%q primary=%q: got %q, want %q", tc.name, tc.primary, got, tc.want)
		}
	}
}
