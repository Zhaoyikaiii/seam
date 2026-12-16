// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"seam/internal/audio"
	"seam/internal/protocol"
)

// Microphone permission is scoped to live, authenticated connections. It is
// never derived from routing presets, focus messages, or a saved peer name.
type MicrophoneStatus struct {
	audio.MicrophoneDevices
	Source  string  `json:"source"`
	Target  string  `json:"target"`
	Request string  `json:"request"`
	Pending bool    `json:"pending"`
	Active  bool    `json:"active"`
	Level   float32 `json:"level"`
	Error   string  `json:"error"`
}

type microphone struct {
	devices   audio.MicrophoneDevices
	source    string
	request   *remotePeer // a peer asking to use this computer's microphone
	pending   bool        // waiting for approval on the source computer
	problem   string
	run       *micRun
	serial    uint32
	lastFrame time.Time
	level     float32
}

type micRun struct {
	done   chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
	peer   *remotePeer
	id     uint32
	input  string
	mixer  *audio.Mixer // only present on the receiver
	ready  bool
}

func (n *Node) microphoneStatusLocked() MicrophoneStatus {
	m := &n.mic
	s := MicrophoneStatus{MicrophoneDevices: m.devices, Source: m.source, Pending: m.pending, Error: m.problem}
	if m.request != nil {
		s.Request = m.request.info.Name
	}
	if m.source == "" {
		return s
	}
	s.Target = n.effectivePointerTargetLocked()
	s.Active = m.run != nil && m.run.ctx.Err() == nil && time.Since(m.lastFrame) < 500*time.Millisecond
	if s.Active {
		s.Level = m.level
	}
	if s.Source != s.Target && !s.Pending {
		if s.Target == n.localName {
			if m.devices.Output == "" {
				s.Error = "cable"
			}
		} else if p := n.peers[s.Target]; p != nil && p.micShared && p.micDevices.Output == "" {
			s.Error = "cable"
		}
	}
	return s
}

func (n *Node) monitorMicrophones(ctx context.Context) {
	probe, ok := n.audioEngine.(audio.MicrophoneProbe)
	if !ok {
		return
	}
	_, canSend := n.audioEngine.(audio.MicrophoneSource)
	_, canReceive := n.audioEngine.(audio.MicrophoneSink)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		d := probe.MicrophoneDevices()
		if !canSend {
			d.Input = ""
		}
		if !canReceive {
			d.Output = ""
		}
		n.mu.Lock()
		if ctx.Err() == nil && n.mic.devices != d {
			if n.mic.devices.Input != d.Input {
				if n.mic.source == n.localName {
					n.resetMicrophoneLocked()
				}
				if p := n.mic.request; p != nil {
					p.micControl("off")
					n.mic.request = nil
				}
			}
			if n.mic.devices.Output != d.Output && n.mic.source != n.localName {
				n.stopMicRunLocked()
				n.mic.problem = ""
			}
			n.mic.devices = d
			for _, p := range n.peers {
				n.advertiseMicrophonesLocked(p)
			}
			n.reconcileMicrophoneLocked()
		}
		n.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (n *Node) advertiseMicrophonesLocked(p *remotePeer) {
	if p.micEnabled {
		body, _ := json.Marshal(n.mic.devices)
		p.queue.pushCtrl(codeMicDevices, body)
	}
}

func (p *remotePeer) micControl(action string) {
	p.queue.pushCtrl(codeMicControl, []byte(action))
}

func (n *Node) SetMicrophone(source string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	m := &n.mic
	if source == "" {
		n.resetMicrophoneLocked()
		return nil
	}
	if n.audioCtx == nil || n.audioCtx.Err() != nil {
		return errors.New("请先连接支持麦克风共享的设备")
	}
	if source == n.localName {
		if m.devices.Input == "" {
			return audio.ErrMicMissing
		}
		// Only peers already paired and connected at the time of selection.
		n.resetMicrophoneLocked()
		for _, p := range n.peers {
			if p.micEnabled && p.fingerprint != "" {
				m.source = source
				p.micShared = true
				p.micControl("share")
			}
		}
		if m.source == "" {
			return errors.New("请先连接支持麦克风共享的设备")
		}
		return nil
	}
	p := n.peers[source]
	if p == nil || !p.micEnabled || p.fingerprint == "" || p.micDevices.Input == "" {
		return errors.New("这台电脑的麦克风已不可用")
	}
	if m.source == source && !m.pending {
		m.problem = ""
		n.stopMicRunLocked()
		n.reconcileMicrophoneLocked()
		return nil
	}
	n.resetMicrophoneLocked()
	m.source, m.pending = source, true
	p.micControl("request")
	return nil
}

// A remote request can only open the confirmation banner. The source
// computer must opt in before any request for audio can start a recording.
func (n *Node) RespondMicrophone(peer string, allow bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	p := n.mic.request
	if p == nil || p.info.Name != peer || n.peers[peer] != p {
		return errors.New("麦克风请求已失效")
	}
	n.mic.request = nil
	if !allow || n.mic.devices.Input == "" {
		p.micControl("off")
		return nil
	}
	n.resetMicrophoneLocked()
	n.mic.source = n.localName
	p.micShared = true
	p.micControl("share")
	return nil
}

func (n *Node) resetMicrophoneLocked() {
	n.stopMicRunLocked()
	m := &n.mic
	for name, p := range n.peers {
		if p.micShared || name == m.source || p == m.request {
			p.micControl("off")
			p.micShared, p.micReady = false, 0
		}
	}
	m.source, m.problem, m.pending, m.request = "", "", false, nil
}

func (n *Node) dropMicrophonePeerLocked(p *remotePeer) {
	m := &n.mic
	if p == m.request {
		m.request = nil
	}
	if m.run != nil && m.run.peer == p {
		n.stopMicRunLocked()
	}
	p.micReady, p.micShared = 0, false
	if m.source == n.localName {
		for _, other := range n.peers {
			if other.micShared {
				return
			}
		}
	} else if m.source != p.info.Name {
		return
	}
	m.source, m.problem, m.pending = "", "", false
}

func (n *Node) stopMicRunLocked() {
	m := &n.mic
	r := m.run
	m.lastFrame, m.level = time.Time{}, 0
	if r == nil || r.ctx.Err() != nil {
		return
	}
	r.cancel()
	if r.mixer != nil {
		if r.ready {
			r.peer.queue.pushCtrl(codeMicReady, make([]byte, 4))
		}
		r.mixer.Clear()
		return
	}
	// Purge unsent speech before the stop marker on the ordered TLS stream.
	r.peer.queue.stopMicrophone(r.id)
}

func (n *Node) reconcileMicrophoneLocked() {
	m := &n.mic
	if n.audioCtx == nil || n.audioCtx.Err() != nil {
		return
	}
	target := n.effectivePointerTargetLocked()
	receiving := m.source != n.localName
	var p *remotePeer
	if !m.pending && m.source != "" && target != m.source {
		if receiving {
			if target == n.localName && m.devices.Output != "" {
				p = n.peers[m.source]
			}
		} else if dest := n.peers[target]; dest != nil && dest.micShared && dest.micReady != 0 && dest.micDevices.Output != "" {
			p = dest
		}
	}
	if r := m.run; r != nil {
		if p != r.peer || receiving != (r.mixer != nil) || (!receiving && r.id != p.micReady) {
			n.stopMicRunLocked()
		}
		// Close the previous native stream before opening a replacement.
		return
	}
	if p == nil || m.problem != "" {
		return
	}
	ctx, cancel := context.WithCancel(n.audioCtx)
	r := &micRun{ctx: ctx, cancel: cancel, peer: p, id: p.micReady, input: m.devices.Input, done: make(chan struct{})}
	if receiving {
		m.serial++
		if m.serial == 0 {
			m.serial++
		}
		r.id, r.mixer = m.serial, audio.NewMixer()
	}
	m.run = r
	go n.runMicrophone(r)
}

// Hold short peaks between panel polls. Silent frames still indicate an
// open stream, so the UI can distinguish digital silence from no packets.
func (m *microphone) observeFrame(pcm []byte) {
	now := time.Now()
	if now.Sub(m.lastFrame) > 500*time.Millisecond {
		m.level = 0
	}
	m.level = max(audio.RMSLevel(pcm), m.level*0.96)
	if m.level < 0.003 {
		m.level = 0
	}
	m.lastFrame = now
}

func (n *Node) runMicrophone(r *micRun) {
	defer close(r.done)
	var err error
	if r.mixer != nil {
		err = n.audioEngine.(audio.MicrophoneSink).RenderMicrophone(r.ctx, r.mixer, func() {
			n.mu.Lock()
			defer n.mu.Unlock()
			if r.ctx.Err() == nil {
				r.ready = true
				r.peer.queue.pushCtrl(codeMicReady, protocol.BE.AppendUint32(nil, r.id))
			}
		})
	} else {
		err = n.audioEngine.(audio.MicrophoneSource).CaptureMicrophone(r.ctx, r.input, func(frame []byte) {
			if len(frame) != audio.MicFrameBytes {
				return
			}
			body := protocol.BE.AppendUint32(make([]byte, 0, 4+len(frame)), r.id)
			body = append(body, frame...)
			n.mu.Lock()
			defer n.mu.Unlock()
			if r.ctx.Err() == nil {
				n.mic.observeFrame(frame)
				r.peer.queue.pushPCM(wireMsg{code: codeMicFrame, body: body})
			}
		})
	}
	n.mu.Lock()
	failed := r.ctx.Err() == nil
	if failed {
		n.stopMicRunLocked()
		switch {
		case errors.Is(err, audio.ErrCableMissing):
			n.mic.problem = "cable"
		case errors.Is(err, audio.ErrMicPermission):
			n.mic.problem = "permission"
		case r.mixer != nil:
			n.mic.problem = "output"
		default:
			n.mic.problem = "device"
		}
		r.peer.micControl(n.mic.problem)
	}
	r.cancel()
	n.mic.run = nil
	n.reconcileMicrophoneLocked()
	n.mu.Unlock()
	if failed {
		n.logger.Printf("audio microphone: %v", err)
	}
}

func (n *Node) receiveMicControlLocked(p *remotePeer, action string) {
	m := &n.mic
	switch action {
	case "request":
		if m.devices.Input == "" || (m.request != nil && m.request != p) {
			p.micControl("off")
		} else if p.micShared {
			p.micControl("share")
		} else if m.request == nil {
			m.request = p
			if n.observer.OnPanel != nil {
				go n.observer.OnPanel()
			}
		}
	case "share":
		if p.micDevices.Input == "" {
			p.micControl("off")
			return
		}
		// This message offers the peer's input. It may only open a virtual sink.
		if m.source != p.info.Name {
			n.dropMicrophonePeerLocked(p)
			n.resetMicrophoneLocked()
		}
		m.source, m.problem, m.pending = p.info.Name, "", false
		n.reconcileMicrophoneLocked()
	case "off":
		n.dropMicrophonePeerLocked(p)
	case "device", "permission":
		if m.source == p.info.Name && !m.pending {
			m.problem = action
			n.stopMicRunLocked()
		}
	case "cable", "output":
		if p.micShared && n.effectivePointerTargetLocked() == p.info.Name {
			m.problem = action
			n.stopMicRunLocked()
		}
	}
}

func (n *Node) receiveMicrophone(p *remotePeer, code string, body []byte) {
	if !p.micEnabled || p.fingerprint == "" {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.peers[p.info.Name] != p {
		return
	}
	m := &n.mic
	switch code {
	case codeMicDevices:
		var devices audio.MicrophoneDevices
		if len(body) > 2048 || json.Unmarshal(body, &devices) != nil {
			return
		}
		if p.micDevices.Input != devices.Input && m.source == p.info.Name {
			n.dropMicrophonePeerLocked(p)
		}
		p.micDevices = devices
		n.reconcileMicrophoneLocked()
	case codeMicControl:
		if len(body) <= 16 {
			n.receiveMicControlLocked(p, string(body))
		}
	case codeMicReady:
		if len(body) == 4 && p.micShared && m.source == n.localName {
			p.micReady = protocol.BE.Uint32(body)
			if p.micReady != 0 {
				m.problem = ""
			}
			n.reconcileMicrophoneLocked()
		}
	case codeMicFrame:
		r := m.run
		if len(body) < 4 || r == nil || r.peer != p || r.mixer == nil || !r.ready || r.ctx.Err() != nil || r.id != protocol.BE.Uint32(body) {
			return
		}
		switch pcm := body[4:]; len(pcm) {
		case 0:
			r.mixer.Clear()
			m.lastFrame, m.level = time.Time{}, 0
		case audio.MicFrameBytes:
			r.mixer.PushMicrophone(pcm)
			m.observeFrame(pcm)
		}
	}
}
