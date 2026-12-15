// SPDX-License-Identifier: GPL-2.0-only

package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTagNormalizationAndComparison(t *testing.T) {
	tag, ver, err := NormalizeTag("0.2.2")
	if err != nil || tag != "v0.2.2" || ver != "0.2.2" {
		t.Fatalf("NormalizeTag(0.2.2) = (%q, %q, %v)", tag, ver, err)
	}
	if _, _, err := NormalizeTag("../v1.0.0"); err == nil {
		t.Fatal("expected traversal tag to fail")
	}
	if CompareVersion("0.2.2", "0.2.1") <= 0 {
		t.Fatal("expected 0.2.2 > 0.2.1")
	}
	if CompareVersion("0.2.2-beta.1", "0.2.2") >= 0 {
		t.Fatal("expected prerelease < stable")
	}
}

func TestCheckAndInstallByTagWithChecksum(t *testing.T) {
	// Build a valid test zip containing "Deskflow Go.exe".
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	fw, err := zw.Create("Deskflow Go.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("new-binary-v0.2.2")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipBytes := zipBuf.Bytes()
	sumBytes := sha256.Sum256(zipBytes)
	sumHex := hex.EncodeToString(sumBytes[:])

	asset := "DeskflowGo-0.2.2-Windows-x64.zip"
	atomXML := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>tag:github.com,2008:Repository/1/v0.2.2</id>
    <link rel="alternate" type="text/html" href="https://github.com/Zhaoyikaiii/deskflow-go/releases/tag/v0.2.2"/>
    <title>Deskflow Go v0.2.2</title>
    <updated>2026-12-15T16:00:00Z</updated>
    <content type="html">&lt;ul&gt;&lt;li&gt;Added touchpad gestures&lt;/li&gt;&lt;/ul&gt;</content>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/1/v0.2.1</id>
    <link rel="alternate" type="text/html" href="https://github.com/Zhaoyikaiii/deskflow-go/releases/tag/v0.2.1"/>
    <title>Deskflow Go v0.2.1</title>
    <updated>2026-12-15T15:00:00Z</updated>
    <content type="html">&lt;ul&gt;&lt;li&gt;Initial release&lt;/li&gt;&lt;/ul&gt;</content>
  </entry>
</feed>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Zhaoyikaiii/deskflow-go/releases/latest":
			http.Redirect(w, r, "/Zhaoyikaiii/deskflow-go/releases/tag/v0.2.2", http.StatusFound)
		case "/Zhaoyikaiii/deskflow-go/releases/tag/v0.2.2":
			w.WriteHeader(http.StatusOK)
		case "/Zhaoyikaiii/deskflow-go/releases.atom":
			_, _ = w.Write([]byte(atomXML))
		case "/Zhaoyikaiii/deskflow-go/releases/download/v0.2.2/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", sumHex, asset)
		case "/Zhaoyikaiii/deskflow-go/releases/download/v0.2.2/" + asset:
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	targetExe := filepath.Join(dir, "Deskflow Go.exe")
	if err := os.WriteFile(targetExe, []byte("old-binary-v0.2.1"), 0o755); err != nil {
		t.Fatal(err)
	}

	relaunchCalled := false
	falseVal := false
	mgr := New(Options{
		Repo:           DefaultRepo,
		BaseURL:        srv.URL,
		CurrentVersion: "0.2.1",
		GOOS:           "windows",
		GOARCH:         "amd64",
		ExePath:        targetExe,
		PID:            4242,
		HTTPClient:     srv.Client(),
		detectTarget:   func(exe string, _ bool) (string, string) { return exe, "" },
		installPkg: func(zipPath, workDir, target string, pid int) (*stagedInstall, bool, error) {
			return &stagedInstall{}, false, swapExecutable(zipPath, workDir, target, pid)
		},
		quitRelaunch: &falseVal,
		OnRelaunch:   func() { relaunchCalled = true },
	})

	st, err := mgr.Check(context.Background())
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if st.Phase != "available" || st.Latest == nil || st.Latest.Tag != "v0.2.2" || !st.Latest.IsNewer {
		t.Fatalf("unexpected check state: %+v", st)
	}
	if len(st.Releases) != 2 {
		t.Fatalf("expected 2 release tags, got %d", len(st.Releases))
	}

	st2, err := mgr.InstallTag(context.Background(), "v0.2.2")
	if err != nil {
		t.Fatalf("InstallTag failed: %v", err)
	}
	if st2.Phase != "ready" {
		t.Fatalf("expected ready phase, got %+v", st2)
	}
	gotBin, err := os.ReadFile(targetExe)
	if err != nil || string(gotBin) != "new-binary-v0.2.2" {
		t.Fatalf("expected swapped binary content, got %q (err=%v)", string(gotBin), err)
	}
	if err := mgr.Restart(); err != nil || !relaunchCalled {
		t.Fatalf("expected Restart to invoke OnRelaunch, err=%v called=%v", err, relaunchCalled)
	}
}
