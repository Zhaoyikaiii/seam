// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"deskflow-go/internal/desktopapp"

	"github.com/egoist/mygo"
)

func main() {
	profile := flag.String("profile", "", "use a separate Deskflow Go settings directory")
	flag.Parse()
	if err := run(*profile); err != nil {
		log.Fatal(err)
	}
}

func run(profile string) error {
	mygo.App.SetName("Deskflow Go")
	panel := &Panel{}
	if profile == "" {
		if !mygo.App.RequestSingleInstanceLock() {
			return nil
		}
		mygo.App.OnSecondInstance(func([]string, string) { panel.show() })
		data, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		profile = filepath.Join(data, "Deskflow Go")
	}
	controller, err := desktopapp.Open(profile)
	if err != nil {
		return err
	}
	defer desktopapp.Shutdown(controller)
	mygo.Bind(controller, panel)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		panel.quitting = true
		controller.Stop()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if panel.shortcut {
			mygo.GlobalShortcut.Unregister(panelShortcut)
		}
		if panel.tray != nil {
			panel.tray.Destroy()
		}
	})
	mygo.App.WhenReady(func() { panel.ready(controller) })
	return mygo.App.Run()
}
