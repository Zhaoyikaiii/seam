//go:build !darwin

// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

func loadWinKeys() func(int32) { return nil }
