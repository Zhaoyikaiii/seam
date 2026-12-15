// SPDX-License-Identifier: GPL-2.0-only

package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// swapExecutable extracts a release zip containing a standalone executable
// (such as Deskflow Go.exe on Windows) and atomically replaces targetExe by
// moving the running binary aside first.
func swapExecutable(zipPath, workDir, targetExe string, pid int) error {
	extractDir := filepath.Join(workDir, "extract")
	if err := ExtractZip(zipPath, extractDir); err != nil {
		return err
	}
	newExe, err := findExtractedExecutable(extractDir, filepath.Base(targetExe))
	if err != nil {
		return err
	}
	targetDir := filepath.Dir(targetExe)
	backup := filepath.Join(targetDir, "."+filepath.Base(targetExe)+".old-"+strconv.Itoa(pid))
	_ = os.Remove(backup)

	if err := os.Rename(targetExe, backup); err != nil {
		return fmt.Errorf("move running executable aside: %w", err)
	}
	if err := os.Rename(newExe, targetExe); err != nil {
		if rollbackErr := os.Rename(backup, targetExe); rollbackErr != nil {
			return errors.Join(fmt.Errorf("install new executable: %w", err), fmt.Errorf("rollback failed: %w", rollbackErr))
		}
		return fmt.Errorf("install new executable: %w", err)
	}
	_ = os.Remove(backup)
	return nil
}

func findExtractedExecutable(extractDir, wantBase string) (string, error) {
	entries, err := os.ReadDir(extractDir)
	if err != nil {
		return "", err
	}
	var fallback string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.EqualFold(name, wantBase) {
			return filepath.Join(extractDir, name), nil
		}
		if strings.HasSuffix(strings.ToLower(name), ".exe") && fallback == "" {
			fallback = filepath.Join(extractDir, name)
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("archive does not contain %s", wantBase)
}

func cleanOldExecutables(exePath string, currentPID int) {
	if exePath == "" {
		return
	}
	if realPath, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = realPath
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(exePath), ".*.old-*"))
	if err != nil {
		return
	}
	for _, match := range matches {
		if isOldBackupName(filepath.Base(match), currentPID) {
			_ = os.RemoveAll(match)
		}
	}
}

func isOldBackupName(name string, currentPID int) bool {
	idx := strings.LastIndex(name, ".old-")
	if idx < 2 || name[0] != '.' {
		return false
	}
	digits := name[idx+len(".old-"):]
	if digits == "" || len(digits) > 10 {
		return false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return false
		}
	}
	return digits != strconv.Itoa(currentPID)
}
