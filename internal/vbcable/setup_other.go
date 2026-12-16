//go:build !windows && !darwin

// SPDX-License-Identifier: GPL-2.0-only

package vbcable

import "errors"

func Available() bool  { return false }
func Run(string) error { return errors.New("VB-CABLE setup is only available on Windows") }
