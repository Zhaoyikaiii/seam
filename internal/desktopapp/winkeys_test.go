// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWinKeysBundlePath(t *testing.T) {
	root := t.TempDir()
	contents := filepath.Join(root, "Seam Test.app", "Contents")
	main := filepath.Join(contents, "MacOS", "Seam")
	bin := filepath.Join(contents, "Frameworks", "libSeamWinKeys.dylib")
	if winKeysPath(main) != "" {
		t.Fatal("advertised a missing helper")
	}
	if err := os.MkdirAll(filepath.Dir(bin), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("test"), 0755); err != nil {
		t.Fatal(err)
	}
	if winKeysPath(main) != bin || winKeysPath(filepath.Join(root, "Seam")) != "" {
		t.Fatal("incorrect bundle resolution")
	}
}

func TestWinKeysRequiresTrustedPeer(t *testing.T) {
	c := &Controller{}
	if c.winKeysHandler() != nil || c.OpenWinKeys("unconnected") == nil {
		t.Fatal("exposed helper without bundle or peer")
	}
	calls := make(chan int32, 4)
	c.winKeys = func(command int32) { calls <- command }
	handler := c.winKeysHandler()
	handler("unknown")
	if !c.lastWinKeys.IsZero() {
		t.Fatal("accepted an untrusted peer")
	}
	c.config.trustPeer("known", "pc")
	handler("known")
	select {
	case command := <-calls:
		if command != winKeysShow {
			t.Fatal("unexpected action")
		}
	case <-time.After(time.Second):
		t.Fatal("trusted request lost")
	}
	before := c.lastWinKeys
	handler("known")
	if c.lastWinKeys != before {
		t.Fatal("repeated launch was not throttled")
	}
}

func TestWinKeysLifecycle(t *testing.T) {
	var calls []int32
	c := &Controller{config: Config{Name: "mac"}, winKeys: func(action int32) { calls = append(calls, action) }}
	StartWinKeys(c)
	if err := c.OpenWinKeys("mac"); err != nil {
		t.Fatal(err)
	}
	StopWinKeys(c)
	if len(calls) != 3 || calls[0] != 0 || calls[1] != 1 || calls[2] != 2 {
		t.Fatalf("wrong module lifecycle %v", calls)
	}
}
