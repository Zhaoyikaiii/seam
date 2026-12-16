// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"seam/internal/audio"
	"seam/internal/protocol"
	"seam/internal/share"
	"seam/internal/transport"
)

type fakeMicMac struct {
	fakeAudio
	denied, unplugged atomic.Bool
	starts, live      atomic.Int32
}

func (a *fakeMicMac) MicrophoneDevices() audio.MicrophoneDevices {
	if a.unplugged.Load() {
		return audio.MicrophoneDevices{}
	}
	return audio.MicrophoneDevices{Input: "USB Mic"}
}

func (a *fakeMicMac) CaptureMicrophone(ctx context.Context, input string, send func([]byte)) error {
	if input != "USB Mic" {
		return audio.ErrMicMissing
	}
	a.starts.Add(1)
	if a.denied.Load() {
		return audio.ErrMicPermission
	}
	a.live.Add(1)
	defer a.live.Add(-1)
	frame := make([]byte, audio.MicFrameBytes)
	binary.LittleEndian.PutUint16(frame, 12345)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			// Even a late callback must not resurrect an old stream.
			send(frame)
			return nil
		case <-ticker.C:
			send(frame)
		}
	}
}

type fakeMicWindows struct {
	fakeAudio
	missing     atomic.Bool
	played, bad atomic.Int32
}

func (a *fakeMicWindows) MicrophoneDevices() audio.MicrophoneDevices {
	return audio.MicrophoneDevices{Output: "CABLE Output"}
}

func (a *fakeMicWindows) RenderMicrophone(ctx context.Context, mixer *audio.Mixer, ready func()) error {
	if a.missing.Load() {
		return audio.ErrCableMissing
	}
	ready()
	buf := make([]byte, audio.FrameBytes)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if mixer.Pop(buf) {
				if binary.LittleEndian.Uint16(buf) != 12345 || binary.LittleEndian.Uint16(buf[2:]) != 12345 {
					a.bad.Add(1)
				}
				a.played.Add(1)
			}
		}
	}
}

func TestMicrophoneFollowsScreenOverTLS(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	wc, wk, wp := makeCert(t, "win")
	mc, mk, mp := makeCert(t, "mac")
	server, err := transport.ServerConfig(wc, wk, mp, false)
	if err != nil {
		t.Fatal(err)
	}
	client, err := transport.ClientConfig(mc, mk, wp)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	macAudio, winAudio := &fakeMicMac{}, &fakeMicWindows{}
	node := func(name string, engine audio.Engine) *Node {
		return NewNode(Options{
			LocalName: name, Device: newFakeDesktop(), AudioEngine: engine,
			Layout: share.Layout{Primary: "win", Screens: map[string]share.Cell{"win": {}, "mac": {Column: 1}}},
			// System audio travels in the opposite direction at the same time.
			Routing: DefaultRouting("mac", "win"),
		})
	}
	win, mac := node("win", winAudio), node("mac", macAudio)
	done := make(chan error, 2)
	go func() { done <- win.Serve(ctx, tls.NewListener(ln, server)) }()
	go func() { done <- mac.Connect(ctx, ln.Addr().String(), client, false) }()
	defer func() {
		cancel()
		for range 2 {
			<-done
		}
	}()
	wait := func(ok func() bool) {
		t.Helper()
		for !ok() {
			if ctx.Err() != nil {
				t.Fatalf("timeout win=%+v mac=%+v", win.Snapshot(), mac.Snapshot())
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	set := func(n *Node, source string) {
		t.Helper()
		if err := n.SetMicrophone(source); err != nil {
			t.Fatal(err)
		}
	}
	wait(func() bool {
		return win.Snapshot().Peers["mac"].Microphone == "USB Mic" && mac.Snapshot().Peers["win"].MicOutput == "CABLE Output" && macAudio.count() > 0
	})
	if mac.SetMicrophone("win") == nil || win.SetMicrophone("win") == nil {
		t.Fatal("accepted unavailable microphone")
	}
	win.handleInput(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 310, Y: 470}})
	wait(func() bool { return mac.Snapshot().PointerFocus == "win" })
	set(win, "mac")
	wait(func() bool { return mac.Snapshot().Microphone.Request == "win" })
	if macAudio.starts.Load() != 0 || !win.Snapshot().Microphone.Pending {
		t.Fatal("remote selection enabled recording without consent")
	}
	if mac.RespondMicrophone("someone-else", true) == nil {
		t.Fatal("unrelated request accepted")
	}
	if err := mac.RespondMicrophone("win", false); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return win.Snapshot().Microphone.Source == "" })
	winAudio.missing.Store(true)
	set(mac, "mac")
	wait(func() bool {
		return win.Snapshot().Microphone.Error == "cable" && mac.Snapshot().Microphone.Error == "cable"
	})
	if macAudio.starts.Load() != 0 {
		t.Fatal("captured without a cable")
	}
	winAudio.missing.Store(false)
	macAudio.denied.Store(true)
	set(mac, "mac")
	wait(func() bool {
		return mac.Snapshot().Microphone.Error == "permission" && win.Snapshot().Microphone.Error == "permission"
	})
	macAudio.denied.Store(false)
	set(mac, "mac")
	wait(func() bool {
		return winAudio.played.Load() > 0 && win.Snapshot().Microphone.Level > 0 && mac.Snapshot().Microphone.Level > 0
	})
	// The physical mouse remains Windows-owned, but the active screen changes.
	win.handleInput(protocol.Event{Kind: protocol.Move, Point: protocol.Point{X: 1919, Y: 500}})
	wait(func() bool {
		s := mac.Snapshot()
		return s.PointerFocus == "mac" && s.ActivePointer == "win" && s.Microphone.Source == "mac" && !win.Snapshot().Microphone.Active && macAudio.live.Load() == 0
	})
	route := win.Snapshot().Routing
	route.Pointer.Target = "win"
	win.SetRouting(route)
	wait(func() bool { return win.Snapshot().Microphone.Active })
	set(win, "")
	wait(func() bool { return mac.Snapshot().Microphone.Source == "" && macAudio.live.Load() == 0 })
	set(win, "mac")
	wait(func() bool { return mac.Snapshot().Microphone.Request == "win" })
	if err := mac.RespondMicrophone("win", true); err != nil {
		t.Fatal(err)
	}
	wait(func() bool { return win.Snapshot().Microphone.Active })
	if winAudio.bad.Load() != 0 || winAudio.count() != 0 || macAudio.count() < 2 {
		t.Fatal("microphone and system audio were not isolated")
	}
	mac.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: protocol.KeyF12, Mods: protocol.Super | protocol.Alt})
	wait(func() bool {
		return mac.Snapshot().Microphone.Source == "" && win.Snapshot().Microphone.Source == "" && macAudio.live.Load() == 0
	})
	mac.SetRouting(route)
	wait(func() bool { return mac.Snapshot().PointerFocus == "win" && win.Snapshot().PointerFocus == "win" })
	set(mac, "mac")
	wait(func() bool { return win.Snapshot().Microphone.Active })
	macAudio.unplugged.Store(true)
	wait(func() bool {
		return win.Snapshot().Peers["mac"].Microphone == "" && macAudio.live.Load() == 0 && win.Snapshot().Microphone.Source == ""
	})
	macAudio.unplugged.Store(false)
	wait(func() bool { return win.Snapshot().Peers["mac"].Microphone == "USB Mic" })
	if macAudio.live.Load() != 0 {
		t.Fatal("replugging enabled recording")
	}
	set(mac, "mac")
	wait(func() bool { return win.Snapshot().Microphone.Active })
	mac.DisconnectPeer("win")
	wait(func() bool {
		return mac.Snapshot().Microphone.Source == "" && win.Snapshot().Microphone.Source == "" && macAudio.live.Load() == 0
	})
}

func TestMicrophoneSilenceAndReset(t *testing.T) {
	m := &microphone{}
	frame := make([]byte, audio.MicFrameBytes)
	m.observeFrame(frame)
	if m.lastFrame.IsZero() || m.level != 0 {
		t.Fatal("silent stream misreported")
	}
	binary.LittleEndian.PutUint16(frame, 25000)
	m.observeFrame(frame)
	if m.level <= 0 {
		t.Fatal("missing meter signal")
	}
	clear(frame)
	for range 150 {
		m.observeFrame(frame)
	}
	if m.level != 0 {
		t.Fatal("meter retained an old signal")
	}
}

func TestStopMicrophonePurgesOnlyQueuedSpeech(t *testing.T) {
	q := newPeerQueue()
	q.pushAudio(audio.Packet{Seq: 1, SampleRate: audio.SampleRate, Channels: audio.Channels})
	for range 20 {
		q.pushPCM(wireMsg{code: codeMicFrame, body: make([]byte, audio.MicFrameBytes+4)})
	}
	if len(q.mic) != 8 || len(q.audio) != 1 {
		t.Fatal("speech backlog affected system audio")
	}
	q.stopMicrophone(17)
	batch, _ := q.popBatch(32)
	if len(batch) != 2 || batch[0].code != codeMicFrame || len(batch[0].body) != 4 ||
		protocol.BE.Uint32(batch[0].body) != 17 || batch[1].code != codeAudio {
		t.Fatal("expected only a stop marker and system audio")
	}
}

func TestMicrophoneRejectsUnselectedAndStaleFrames(t *testing.T) {
	n := NewNode(Options{LocalName: "win", Device: newFakeDesktop(), AudioEngine: &fakeMicWindows{}})
	p := &remotePeer{info: PeerInfo{Name: "mac"}, micEnabled: true, micDevices: audio.MicrophoneDevices{Input: "USB Mic"}}
	n.mic.devices = audio.MicrophoneDevices{Output: "CABLE Output"}
	n.audioCtx = t.Context()
	n.peers["mac"] = p
	if n.SetMicrophone("mac") == nil {
		t.Fatal("accepted peer without a TLS identity")
	}
	p.micEnabled, p.fingerprint = false, "abc"
	if n.SetMicrophone("mac") == nil {
		t.Fatal("accepted legacy peer")
	}
	p.micEnabled = true
	m := audio.NewMixer()
	n.mic.run = &micRun{ctx: t.Context(), peer: p, id: 2, mixer: m, ready: true}
	body := make([]byte, audio.MicFrameBytes+4)
	protocol.BE.PutUint32(body, 2)
	n.receiveMicrophone(&remotePeer{info: p.info}, codeMicFrame, body)
	n.receiveMicrophone(p, codeMicFrame, body[:len(body)-1])
	n.receiveMicrophone(p, codeMicFrame, nil)
	protocol.BE.PutUint32(body, 1)
	n.receiveMicrophone(p, codeMicFrame, body)
	if m.Pop(make([]byte, audio.FrameBytes)) {
		t.Fatal("untrusted or stale audio reached cable")
	}
}
