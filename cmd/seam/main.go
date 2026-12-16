// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"seam/internal/audio"
	"seam/internal/desktopapp"
	"seam/internal/updater"
	"seam/internal/vbcable"

	"github.com/egoist/mygo"
)

const fallbackAppVersion = "0.3.2"

func resolveAppVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return fallbackAppVersion
}

func main() {
	profile := flag.String("profile", "", "use a separate Seam settings directory")
	installCable := flag.Bool("install-vb-cable", false, "install the bundled Windows VB-CABLE driver and offer to restart Windows")
	checkAudio := flag.Bool("check-audio", false, "check system audio levels for 10 seconds without sharing input or sending audio")
	flag.Parse()
	if *installCable {
		if runtime.GOOS != "windows" {
			log.Fatal("--install-vb-cable requires Windows")
		}
		if err := vbcable.Run(""); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *checkAudio {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		frames := 0
		var peak float32
		err := audio.NewEngine().Capture(ctx, false, func(pcm []byte) {
			frames++
			peak = max(peak, audio.RMSLevel(pcm))
		})
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("system audio: frames=%d peak=%.5f", frames, peak)
		if peak == 0 {
			log.Fatal("no signal: play sound and check system audio recording permission")
		}
		return
	}
	if err := run(*profile); err != nil {
		log.Fatal(err)
	}
}

func run(profile string) error {
	mygo.App.SetName("Seam")
	panel := &Panel{}
	if profile == "" {
		if !mygo.App.RequestSingleInstanceLock() {
			return nil
		}
		updater.CleanLeftovers()
		if err := audio.RestoreAudioDefaults(); err != nil {
			log.Printf("restore Windows audio defaults: %v", err)
		}
		mygo.App.OnSecondInstance(func([]string, string) { panel.show() })
		data, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		profile = filepath.Join(data, "Seam")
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
		desktopapp.StopWinKeys(controller)
		panel.unregisterShortcut()
		if panel.tray != nil {
			panel.tray.Destroy()
		}
	})
	mygo.App.WhenReady(func() {
		panel.ready(controller)
		desktopapp.StartWinKeys(controller)
	})
	return mygo.App.Run()
}
