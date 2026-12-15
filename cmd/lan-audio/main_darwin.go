// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"fmt"

	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ebitengine/purego"
)

func main() {
	if err := send(); err != nil {
		log.Fatal(err)
	}
}
func send() error {
	addr := strings.Fields(os.Getenv("SSH_CONNECTION"))
	if len(os.Args) != 2 || len(addr) != 4 || !net.ParseIP(addr[0]).IsPrivate() || !net.ParseIP(addr[2]).IsPrivate() {
		return fmt.Errorf("home LAN only")
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(bin)
	lib, err := purego.Dlopen(filepath.Join(dir, "libopus.0.dylib"), purego.RTLD_NOW)
	if err != nil {
		return err
	}
	var create func(int32, int32, int32, *int32) uintptr
	var encode func(uintptr, *byte, int32, *byte, int32) int32
	var destroy func(uintptr)
	purego.RegisterLibFunc(&create, lib, "opus_encoder_create")
	purego.RegisterLibFunc(&encode, lib, "opus_encode")
	purego.RegisterLibFunc(&destroy, lib, "opus_encoder_destroy")
	var code int32
	enc := create(48000, 2, 2049, &code)
	if code != 0 {
		return fmt.Errorf("opus %d", code)
	}
	defer destroy(enc)
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(addr[2])})
	if err != nil {
		return err
	}
	defer u.Close()
	var secret [32]byte
	rand.Read(secret[:])
	block, err := aes.NewCipher(secret[:])
	if err != nil {
		return err
	}
	a, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	fmt.Printf("%d %x\n", u.LocalAddr().(*net.UDPAddr).Port, secret)
	var hello [32]byte
	u.SetReadDeadline(time.Now().Add(7 * time.Second))
	n, dst, err := u.ReadFromUDP(hello[:])
	if err != nil {
		return err
	}
	if dst.IP.String() != addr[0] || n != 8 || string(hello[:n]) != "seam-udp" {
		return fmt.Errorf("wrong peer")
	}
	// SSH 控制连接关闭时立即停止读取音频，退出后管道关闭，采集应用解静音。
	go func() { io.Copy(io.Discard, os.Stdin); os.Exit(0) }()
	go func() {
		u.SetReadDeadline(time.Now().Add(5 * time.Second))
		for {
			n, from, e := u.ReadFromUDP(hello[:])
			if e != nil {
				os.Exit(0)
			}
			if !from.IP.Equal(dst.IP) || from.Port != dst.Port || n != 8 || string(hello[:n]) != "seam-udp" {
				continue
			}
			u.SetReadDeadline(time.Now().Add(5 * time.Second))
		}
	}()
	mode := "unmuted"
	if os.Args[1] == "mute" {
		mode = "mute"
	}
	cmd := exec.Command(filepath.Join(dir, "capture.sh"), mode)
	pcm, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	defer pcm.Close()
	var raw [3840]byte
	var history [13][255]byte
	var sizes [13]int
	for i := 0; ; i++ {
		if _, err := io.ReadFull(pcm, raw[:]); err != nil {
			return err
		}
		j := i % 13
		l := int(encode(enc, &raw[0], 960, &history[j][0], 255))
		if l <= 0 {
			return fmt.Errorf("encode: %d", l)
		}
		sizes[j] = l
		var nonce [12]byte
		binary.BigEndian.PutUint64(nonce[4:], uint64(i))
		payload := make([]byte, 0, 1028)
		for _, lag := range []int{0, 3, 7, 12} {
			k := (i + 13 - lag) % 13
			payload = binary.BigEndian.AppendUint16(payload, uint16(sizes[k]))
			payload = append(payload, history[k][:sizes[k]]...)
		}
		pkt := a.Seal(nonce[:], nonce[:], payload, nil)
		if _, err := u.WriteToUDP(pkt, dst); err != nil {
			return err
		}
	}
}
