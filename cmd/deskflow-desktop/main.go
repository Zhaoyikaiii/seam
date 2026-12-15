// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"deskflow-go/internal/desktopapp"
	"deskflow-go/internal/updater"

	"github.com/egoist/mygo"
)

const fallbackAppVersion = "0.2.2"

func resolveAppVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return fallbackAppVersion
}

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
		updater.CleanLeftovers()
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
	upd := updater.New(updater.Options{
		CurrentVersion: resolveAppVersion(),
		IsDev:          mygo.IsDev(),
		OnQuit:         mygo.App.Quit,
		OnRelaunch:     func() { mygo.App.Relaunch() },
		OnOpenURL:      mygo.Shell.OpenExternal,
	})
	desktopapp.AttachUpdater(controller, upd)
	mygo.Bind(controller, panel)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		panel.quitting = true
		controller.Stop()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		panel.unregisterShortcut()
		if panel.tray != nil {
			panel.tray.Destroy()
		}
	})
	mygo.App.WhenReady(func() { panel.ready(controller) })
	return mygo.App.Run()
}
