// SPDX-License-Identifier: GPL-2.0-only

//go:build darwin

package updater

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type stagedInstall struct {
	work   string
	bundle string
	target string
	helper *exec.Cmd
}

func detectPlatformTarget(exePath string, isDev bool) (string, string) {
	if isDev || exePath == "" {
		return "", "dev_build"
	}
	if realPath, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = realPath
	}
	// Expected layout: /Applications/Deskflow Go.app/Contents/MacOS/Deskflow Go
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(exePath)))
	if !strings.HasSuffix(bundle, ".app") {
		return "", "dev_build"
	}
	if !isDirWritable(filepath.Dir(bundle)) {
		return bundle, "not_writable"
	}
	return bundle, ""
}

const installAfterExitScript = `pid=$1 target=$2 new=$3 work=$4
trap '' HUP
while kill -0 "$pid" 2>/dev/null; do
	sleep 0.1
done
if mv "$target" "$work/old"; then
	if ! mv "$new" "$target"; then
		mv "$work/old" "$target" || true
		rm -rf "$work"
		exit 1
	fi
else
	rm -rf "$work"
	exit 1
fi
/usr/bin/xattr -dr com.apple.quarantine "$target" 2>/dev/null || true
relaunch=
if [ -e "$work/relaunch" ]; then relaunch=1; fi
rm -rf "$work"
if [ -n "$relaunch" ]; then
	exec /usr/bin/open "$target"
fi
`

func installPlatformPackage(zipPath, workDir, targetBundle string, pid int) (*stagedInstall, bool, error) {
	if err := ValidateZip(zipPath); err != nil {
		return nil, false, err
	}
	extractDir := filepath.Join(workDir, "extract")
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return nil, false, err
	}
	out, err := exec.Command("/usr/bin/ditto", "-x", "-k", zipPath, extractDir).CombinedOutput()
	if err != nil {
		return nil, false, fmt.Errorf("extract macOS bundle: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	bundle, err := findExtractedBundle(extractDir)
	if err != nil {
		return nil, false, err
	}
	_ = exec.Command("/usr/bin/xattr", "-dr", "com.apple.quarantine", bundle).Run()

	cmd := exec.Command("/bin/sh", "-c", installAfterExitScript, "deskflow-update", strconv.Itoa(pid), targetBundle, bundle, workDir)
	if err := cmd.Start(); err != nil {
		return nil, false, fmt.Errorf("start macOS update helper: %w", err)
	}
	return &stagedInstall{
		work:   workDir,
		bundle: bundle,
		target: targetBundle,
		helper: cmd,
	}, true, nil
}

func findExtractedBundle(extractDir string) (string, error) {
	entries, err := os.ReadDir(extractDir)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasSuffix(entry.Name(), ".app") {
			continue
		}
		candidate := filepath.Join(extractDir, entry.Name())
		if info, err := os.Stat(filepath.Join(candidate, "Contents", "MacOS")); err == nil && info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("archive does not contain a valid .app bundle")
}

func markStagedRelaunch(staged *stagedInstall) error {
	if staged == nil {
		return errors.New("no staged update")
	}
	return os.WriteFile(filepath.Join(staged.work, "relaunch"), []byte("1\n"), 0o644)
}

func cancelStagedInstall(staged *stagedInstall) {
	if staged == nil {
		return
	}
	if staged.helper != nil && staged.helper.Process != nil {
		_ = staged.helper.Process.Kill()
		_ = staged.helper.Wait()
	}
	_ = os.RemoveAll(staged.work)
}

func usesQuitForRelaunch() bool {
	return true
}

func cleanPlatformLeftovers(string) {}
