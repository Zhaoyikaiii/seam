//go:build darwin

// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"bytes"
	"os/exec"

	"deskflow-go/internal/protocol"
)

func (d *darwinDesktop) ReadClipboard() (string, error) {
	if !d.clipboard {
		return "", ErrNoText
	}
	out, err := exec.Command("pbpaste").Output()
	if err != nil {
		return "", ErrNoText
	}
	text := string(out)
	if !protocol.ValidText(text) {
		return "", ErrNoText
	}
	return text, nil
}

func (d *darwinDesktop) WriteClipboard(text string) error {
	if !d.clipboard || !protocol.ValidText(text) {
		return ErrNoText
	}
	cmd := exec.Command("pbcopy")
	cmd.Stdin = bytes.NewBufferString(text)
	return cmd.Run()
}
