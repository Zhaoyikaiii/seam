// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"errors"
	"os"
	"path/filepath"
	"time"
)

// This is the complete interface to Seam's Swift module. No action names,
// paths, or arguments from the network are passed to native code.
const (
	winKeysStart int32 = iota
	winKeysShow
	winKeysStop
)

func winKeysPath(exe string) string {
	macOS := filepath.Dir(exe)
	contents := filepath.Dir(macOS)
	if filepath.Base(macOS) != "MacOS" || filepath.Base(contents) != "Contents" || filepath.Ext(filepath.Dir(contents)) != ".app" {
		return ""
	}
	path := filepath.Join(contents, "Frameworks", "libSeamWinKeys.dylib")
	// Do not resolve a library through a link outside the app bundle.
	dir, err := os.Lstat(filepath.Dir(path))
	if err != nil || !dir.IsDir() {
		return ""
	}
	lib, err := os.Lstat(path)
	if err != nil || !lib.Mode().IsRegular() {
		return ""
	}
	return path
}

func StartWinKeys(c *Controller) {
	if c.winKeys != nil {
		c.winKeys(winKeysStart)
	}
}

func StopWinKeys(c *Controller) {
	if c.winKeys != nil {
		c.winKeys(winKeysStop)
	}
}

func (c *Controller) winKeysHandler() func(string) {
	if c.winKeys == nil {
		return nil
	}
	return func(fp string) {
		c.mu.Lock()
		allowed := c.config.isTrustedFingerprint(fp) && time.Since(c.lastWinKeys) > time.Second
		if allowed {
			c.lastWinKeys = time.Now()
		}
		c.mu.Unlock()
		if allowed {
			go c.winKeys(winKeysShow)
		}
	}
}

func (c *Controller) OpenWinKeys(target string) error {
	c.mu.Lock()
	local, node := c.config.localName(), c.node
	c.mu.Unlock()
	if target == local {
		if c.winKeys == nil {
			return errors.New("此版本未内置 WinKeys")
		}
		c.winKeys(winKeysShow)
		return nil
	}
	if node == nil {
		return errors.New("尚未连接 Mac")
	}
	return node.RequestWinKeys(target)
}
