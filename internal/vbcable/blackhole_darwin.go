// SPDX-License-Identifier: GPL-2.0-only

package vbcable

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"seam/internal/audio"
)

func Available() bool {
	return audio.NewEngine().(audio.MicrophoneProbe).MicrophoneDevices().Output != ""
}

// Start only from the local setup command. The signed Installer package
// prompts for administrator approval in the standard macOS interface.
func Run(_ string) error {
	if Available() {
		return nil
	}
	const file = "BlackHole2ch-0.7.1.pkg"
	const hash = "57b540f27a3e29c37e310e01bee0fdfab76733087e47f997ef9dccf851400dcf"
	client := http.Client{Timeout: 45 * time.Second}
	response, err := client.Get("https://existential.audio/downloads/" + file)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("BlackHole: %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
		return errors.New("BlackHole package SHA-256 mismatch")
	}
	dir, err := os.MkdirTemp("", "seam-blackhole-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, file)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	if err := exec.Command("/usr/sbin/pkgutil", "--check-signature", path).Run(); err != nil {
		return fmt.Errorf("BlackHole signature: %w", err)
	}
	return exec.Command("/usr/bin/open", "-W", path).Run()
}
