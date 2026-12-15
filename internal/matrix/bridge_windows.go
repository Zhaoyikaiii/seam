// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"bufio"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"time"
	"unsafe"

	"seam/internal/audio"
)

var (
	homePC    = os.Getenv("SEAM_LAN_LOCAL_IP")
	homeMac   = os.Getenv("SEAM_LAN_MAC_IP")
	macSource = os.Getenv("SEAM_LAN_PEER")
	macPin    = os.Getenv("SEAM_LAN_PIN")
)

func validLANPair(local, remote string) bool {
	a, b := net.ParseIP(local), net.ParseIP(remote)
	return a.To4() != nil && b.To4() != nil && a.IsPrivate() && b.IsPrivate() && !a.Equal(b)
}

func (n *Node) receiveMac(ctx context.Context, mute bool) {
	for ctx.Err() == nil {
		err := n.lanSession(ctx, mute)
		if ctx.Err() != nil {
			return
		}
		n.logger.Printf("audio LAN: %v", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(4 * time.Second):
		}
	}
}

func (n *Node) lanSession(ctx context.Context, mute bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	local := &net.UDPAddr{IP: net.ParseIP(homePC)}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dll, err := syscall.LoadDLL(filepath.Join(filepath.Dir(exe), "opus.dll"))
	if err != nil {
		return err
	}
	defer dll.Release()
	create, err := dll.FindProc("opus_decoder_create")
	if err != nil {
		return err
	}
	destroy, err := dll.FindProc("opus_decoder_destroy")
	if err != nil {
		return err
	}
	decode, err := dll.FindProc("opus_decode")
	if err != nil {
		return err
	}
	var code int32
	decoder, _, _ := create.Call(48000, 2, uintptr(unsafe.Pointer(&code)))
	if decoder == 0 {
		return fmt.Errorf("opus create: %d", code)
	}
	defer destroy.Call(decoder)
	mode := "unmuted"
	if mute {
		mode = "mute"
	}
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), "System32", "OpenSSH", "ssh.exe"), "-T", "-b", homePC, "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=3", "-o", "ServerAliveCountMax=2", "-o", "HostName="+homeMac, homeMac, "~/.local/share/seam-lan/seam-lan", mode)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	input, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer input.Close()
	r, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() { cancel(); cmd.Wait() }()
	var port int
	var hexKey string
	timer := time.AfterFunc(12*time.Second, cancel)
	_, err = fmt.Fscanln(bufio.NewReader(r), &port, &hexKey)
	timer.Stop()
	if err != nil {
		return fmt.Errorf("handshake: %w", err)
	}
	secret, err := hex.DecodeString(hexKey)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(secret)
	if err != nil {
		return err
	}
	a, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	u, err := net.DialUDP("udp4", local, &net.UDPAddr{IP: net.ParseIP(homeMac), Port: port})
	if err != nil {
		return err
	}
	defer u.Close()
	hello := []byte("seam-udp")
	if _, err = u.Write(hello); err != nil {
		return err
	}
	incoming := make(chan lanPacket, 32)
	go func() {
		defer close(incoming)
		for {
			var b [1400]byte
			count, e := u.Read(b[:])
			if e != nil {
				return
			}
			if count < 28 {
				continue
			}
			data, e := a.Open(nil, b[:12], b[12:count], nil)
			if e != nil {
				continue
			}
			p := lanPacket{int(binary.BigEndian.Uint64(b[4:12])), data}
			select {
			case incoming <- p:
			case <-ctx.Done():
				return
			}
		}
	}()
	keep := time.NewTicker(time.Second)
	defer keep.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	last := time.Now()
	var q playout
	var pcm [audio.FrameBytes * 2]byte
	var decoded, recovered, lost int
	var lastStats time.Time
	logStats := func() {
		f, e := os.OpenFile(filepath.Join(os.Getenv("LOCALAPPDATA"), "Seam", "lan-stats.txt"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e == nil {
			fmt.Fprintf(f, "%s LAN %s -> %s Opus 48k stereo, decoded=%d recovered=%d concealed=%d skipped=%d queued=%d\n", time.Now().Format(time.RFC3339), u.RemoteAddr(), u.LocalAddr(), decoded, recovered, lost, q.skipped, len(q.frames))
			f.Close()
		}
	}
	defer logStats()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case p, ok := <-incoming:
			if !ok {
				return io.EOF
			}
			last = time.Now()
			q.add(p)
		case <-keep.C:
			if time.Since(last) > 4*time.Second {
				return fmt.Errorf("no audio packets")
			}
			if _, err = u.Write(hello); err != nil {
				return err
			}
			if decoded < 100 || time.Since(lastStats) >= 5*time.Second {
				lastStats = time.Now()
				logStats()
			}
		case <-tick.C:
			f, play := q.take()
			if !play {
				continue
			}
			var ptr *byte
			if len(f.data) > 0 {
				ptr = &f.data[0]
				if f.backup {
					recovered++
				}
			} else {
				lost++
			}
			ret, _, _ := decode.Call(decoder, uintptr(unsafe.Pointer(ptr)), uintptr(len(f.data)), uintptr(unsafe.Pointer(&pcm[0])), 960, 0)
			if int32(ret) != 960 {
				return fmt.Errorf("opus decode %d", int32(ret))
			}
			decoded++
			n.mu.Lock()
			if ctx.Err() == nil {
				n.mixer.Push(macSource, pcm[:audio.FrameBytes])
				n.mixer.Push(macSource, pcm[audio.FrameBytes:])
			}
			n.mu.Unlock()
		}
	}
}

func (n *Node) syncMacStream(render bool, ar AudioRoute) {
	p := n.peers[macSource]
	required := render && p != nil && macPin != "" && p.fingerprint == macPin && validLANPair(homePC, homeMac) && (len(ar.Sources) == 0 || slices.Contains(ar.Sources, macSource))
	if n.macStreamCancel != nil && (!required || n.macMuted != ar.MuteSource) {
		n.macStreamCancel()
		n.macStreamCancel = nil
		n.mixer.Remove(macSource)
	}
	if !required || n.macStreamCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(n.audioCtx)
	n.macStreamCancel = cancel
	n.macMuted = ar.MuteSource
	go n.receiveMac(ctx, ar.MuteSource)
}
