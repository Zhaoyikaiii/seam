// SPDX-License-Identifier: GPL-2.0-only

//go:build !darwin && !windows

package updater

type stagedInstall struct{}

func detectPlatformTarget(string, bool) (string, string) {
	return "", "unsupported_platform"
}

func installPlatformPackage(string, string, string, int) (*stagedInstall, bool, error) {
	return nil, false, ErrUnsupportedPlatform
}

func markStagedRelaunch(*stagedInstall) error { return ErrUnsupportedPlatform }

func cancelStagedInstall(*stagedInstall) {}

func usesQuitForRelaunch() bool { return false }

func cleanPlatformLeftovers(string) {}
