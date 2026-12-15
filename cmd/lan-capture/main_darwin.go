// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"log"
	"os"

	"seam/internal/audio"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("expected output FIFO and mute mode")
	}
	info, err := os.Lstat(os.Args[1])
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		log.Fatal("expected a named pipe")
	}
	out, err := os.OpenFile(os.Args[1], os.O_WRONLY, 0)
	if err != nil {
		log.Fatal(err)
	}
	defer out.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err = audio.NewEngine().Capture(ctx, os.Args[2] == "mute", func(frame []byte) {
		if _, err := out.Write(frame); err != nil {
			cancel()
		}
	})
	if err != nil {
		log.Fatal(err)
	}
}
