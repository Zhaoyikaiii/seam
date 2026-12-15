// SPDX-License-Identifier: GPL-2.0-only

//go:build windows

package updater

import (
	"os"
	"path/filepath"
)

type stagedInstall struct{}

func detectPlatformTarget(exePath string, isDev bool) (string, string) {
	if isDev || exePath == "" {
		return "", "dev_build"
	}
	if realPath, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = realPath
	}
	if !isDirWritable(filepath.Dir(exePath)) {
		return exePath, "not_writable"
	}
	return exePath, ""
}

func installPlatformPackage(zipPath, workDir, targetExe string, pid int) (*stagedInstall, bool, error) {
	if err := swapExecutable(zipPath, workDir, targetExe, pid); err != nil {
		return nil, false, err
	}
	return &stagedInstall{}, false, nil
}

func markStagedRelaunch(*stagedInstall) error { return nil }

func cancelStagedInstall(*stagedInstall) {}

func usesQuitForRelaunch() bool {
	return false
}

func cleanPlatformLeftovers(exePath string) {
	cleanOldExecutables(exePath, os.Getpid())
}
