// SPDX-License-Identifier: GPL-2.0-only

package vbcable

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Exercise the actual embedded ZIP and Windows trust provider, without
// starting the installer or modifying any Windows device.
func TestBundledDriver(t *testing.T) {
	dir := t.TempDir()
	if err := unpack(driverZip, dir); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, setupName)
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != "734c35dfa6d98f48782a451633ceb471166ec70d60482fd89a1123d0ee3c4f41" {
		t.Fatal("unexpected installer")
	}
	if err := verifySignature(exe); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"readme.txt", "vbaudio_cable64_win10.cat", "vbaudio_cable64_win10.sys", "vbMmeCable64_win10.inf"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	bad := bytes.Clone(driverZip)
	bad[len(bad)/2] ^= 1
	empty := t.TempDir()
	if err := unpack(bad, empty); err == nil {
		t.Fatal("modified archive accepted")
	}
	if files, err := os.ReadDir(empty); err != nil || len(files) != 0 {
		t.Fatal("invalid archive wrote files")
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && unsafe.Sizeof(shellExecuteInfo{}) != 112 {
		t.Fatalf("unexpected SHELLEXECUTEINFOW size %d", unsafe.Sizeof(shellExecuteInfo{}))
	}
}

func TestInstallAndRestartDecisions(t *testing.T) {
	failure := errors.New("install failed")
	for _, tc := range []struct {
		name                               string
		present, consent, detected, reboot bool
		installErr                         error
		want                               string
		wantErr                            bool
	}{
		{name: "already installed", present: true, want: "probe info"},
		{name: "no consent", want: "probe ask"},
		{name: "cancel UAC", consent: true, installErr: windows.ERROR_CANCELLED, want: "probe ask install", wantErr: true},
		{name: "install error", consent: true, installErr: failure, want: "probe ask install", wantErr: true},
		{name: "not registered", consent: true, reboot: true, want: "probe ask install probe", wantErr: true},
		{name: "later", consent: true, detected: true, want: "probe ask install probe confirm"},
		{name: "now", consent: true, detected: true, reboot: true, want: "probe ask install probe confirm restart"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			ran := false
			log := func(s string) { calls = append(calls, s) }
			w := wizard{
				check:   func() (bool, error) { log("probe"); return tc.present || ran && tc.detected, nil },
				install: func() error { log("install"); ran = true; return tc.installErr },
				restart: func() error { log("restart"); return nil },
				dialog: func(s string, flags uint32) bool {
					if flags&windows.MB_YESNO == 0 {
						log("info")
						return false
					}
					if flags&windows.MB_DEFBUTTON2 == 0 {
						t.Fatal("prompt must default to No")
					}
					if ran {
						if !strings.Contains(s, "Restart Windows") {
							t.Fatal("missing restart warning")
						}
						log("confirm")
						return tc.reboot
					}
					if !strings.Contains(s, "www.vb-cable.com") || !strings.Contains(s, "donationware") {
						t.Fatal("missing vendor disclosure")
					}
					log("ask")
					return tc.consent
				},
			}
			if err := w.run(); (err != nil) != tc.wantErr {
				t.Fatalf("error: %v", err)
			}
			if got := strings.Join(calls, " "); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
