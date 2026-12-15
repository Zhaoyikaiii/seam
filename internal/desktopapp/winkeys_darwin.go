// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"log"
	"os"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

// Keep Swift and its Objective-C classes loaded for the lifetime of Seam.
// Executables outside a packaged app do not load a library from the cwd.
func loadWinKeys() func(int32) {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	path := winKeysPath(exe)
	if path == "" {
		return nil
	}
	lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		log.Printf("load WinKeys: %v", err)
		return nil
	}
	sym, err := purego.Dlsym(lib, "seam_winkeys")
	if err != nil {
		log.Printf("WinKeys entry point: %v", err)
		return nil
	}
	var invoke func(int32)
	purego.RegisterFunc(&invoke, sym)
	return func(action int32) {
		mygo.RunOnMain(func() { invoke(action) })
	}
}
