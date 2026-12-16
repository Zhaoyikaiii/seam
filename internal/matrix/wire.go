// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"seam/internal/audio"
	"seam/internal/protocol"
	"seam/internal/share"
)

const (
	ProtocolVersion = 1

	codeHello        = "MHEL"
	codePairWait     = "MREQ"
	codePairAccept   = "MACC"
	codePairReject   = "MREJ"
	codeRoute        = "MRTE"
	codeFocus        = "MFOC"
	codePointerStart = "MPST"
	codePointerOwner = "MOWN"
	codeLayout       = "MLAY"
	codePointer      = "MPTR"
	codeKeyboard     = "MKEY"
	codeAudio        = "MAUD"
	codeMicReady     = "MMRD"
	codeMicFrame     = "MMIC"
	codeMicDevices   = "MMDV"
	codeMicControl   = "MMCT"
	codeClipboard    = "MCLP"
	codeClipState    = "MCST"
	codeClipChunk    = "MCCK"
	codeWinKeys      = "MWKS"
	codePing         = "MPNG"
	codePong         = "MPON"
)

var errBadFrame = errors.New("invalid matrix frame")

type helloPayload struct {
	Version         int           `json:"version"`
	Name            string        `json:"name"`
	OS              string        `json:"os"`
	Bounds          protocol.Rect `json:"bounds"`
	PointerDeltas   bool          `json:"pointerDeltas,omitempty"`
	SharedClipboard bool          `json:"sharedClipboard,omitempty"`
	WinKeys         bool          `json:"winKeys,omitempty"`
	AudioCapture    bool          `json:"audioCapture"`
	AudioRender     bool          `json:"audioRender"`
	MicFollow       bool          `json:"micFollow,omitempty"`
}

func encodeHello(h helloPayload) ([]byte, error) {
	return json.Marshal(h)
}

func decodeHello(raw []byte) (helloPayload, error) {
	var h helloPayload
	if err := json.Unmarshal(raw, &h); err != nil {
		return helloPayload{}, fmt.Errorf("%w: %w", errBadFrame, err)
	}
	if h.Version != ProtocolVersion || h.Name == "" {
		return helloPayload{}, fmt.Errorf("%w: unsupported hello", errBadFrame)
	}
	return h, nil
}

type layoutPayload struct {
	ActiveID string       `json:"activeId"`
	Layout   share.Layout `json:"layout"`
}

func encodeLayout(lp layoutPayload) ([]byte, error) {
	return json.Marshal(lp)
}

func decodeLayout(raw []byte) (layoutPayload, error) {
	var lp layoutPayload
	if err := json.Unmarshal(raw, &lp); err != nil {
		return layoutPayload{}, fmt.Errorf("%w: %w", errBadFrame, err)
	}
	if err := lp.Layout.Validate(); err != nil {
		return layoutPayload{}, fmt.Errorf("%w: %w", errBadFrame, err)
	}
	return lp, nil
}

func encodeRoute(r RoutingState) ([]byte, error) {
	return json.Marshal(r)
}

func decodeRoute(raw []byte) (RoutingState, error) {
	var r RoutingState
	if err := json.Unmarshal(raw, &r); err != nil {
		return RoutingState{}, fmt.Errorf("%w: %w", errBadFrame, err)
	}
	return r, nil
}

func encodeEventBody(e protocol.Event) []byte {
	// Wrap the standard Deskflow event frame inside MPTR/MKEY so we reuse battle-tested encoding.
	return protocol.AppendEvent(nil, e, protocol.MaxMinor)
}

func decodeEventBody(body []byte) (protocol.Event, error) {
	if len(body) < 8 {
		return protocol.Event{}, errBadFrame
	}
	size := protocol.BE.Uint32(body[:4])
	if int(size) != len(body)-4 || size < 4 {
		return protocol.Event{}, errBadFrame
	}
	code, inner := protocol.Parts(body[4:])
	e, ok, err := protocol.ParseEvent(code, inner, protocol.MaxMinor)
	if err != nil || !ok {
		return protocol.Event{}, fmt.Errorf("%w: %w", errBadFrame, err)
	}
	return e, nil
}

type wireMsg struct {
	code string
	body []byte
}

// peerQueue prioritizes control & input frames over audio frames, dropping oldest audio if congested.
type peerQueue struct {
	mu     sync.Mutex
	closed bool
	ctrl   []wireMsg
	input  []wireMsg
	audio  []wireMsg
	mic    []wireMsg
	clip   *clipboardTransfer
	ready  chan struct{}
}

func newPeerQueue() *peerQueue {
	return &peerQueue{ready: make(chan struct{}, 1)}
}

func (q *peerQueue) signal() {
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

func (q *peerQueue) pushCtrl(code string, body []byte) bool {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return false
	}
	q.ctrl = append(q.ctrl, wireMsg{code: code, body: body})
	q.mu.Unlock()
	q.signal()
	return true
}

func (q *peerQueue) pushInput(code string, body []byte) bool {
	q.mu.Lock()
	if q.closed || len(q.input) >= 512 {
		q.mu.Unlock()
		return false
	}
	q.input = append(q.input, wireMsg{code: code, body: body})
	q.mu.Unlock()
	q.signal()
	return true
}

func (q *peerQueue) pushAudio(pkt audio.Packet) {
	q.pushPCM(wireMsg{code: codeAudio, body: audio.EncodePacket(nil, pkt)})
}

func (q *peerQueue) pushPCM(msg wireMsg) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	const maxAudioQueued = 8
	stream := &q.audio
	if msg.code == codeMicFrame {
		stream = &q.mic
	}
	if len(*stream) >= maxAudioQueued {
		copy(*stream, (*stream)[1:])
		(*stream)[len(*stream)-1] = msg
	} else {
		*stream = append(*stream, msg)
	}
	q.mu.Unlock()
	q.signal()
}

// Stop markers take priority over speech still waiting in the queue.
func (q *peerQueue) stopMicrophone(id uint32) {
	q.mu.Lock()
	q.mic = nil
	if !q.closed {
		q.ctrl = append(q.ctrl, wireMsg{code: codeMicFrame, body: protocol.BE.AppendUint32(nil, id)})
	}
	q.mu.Unlock()
	q.signal()
}

func (q *peerQueue) popBatch(maxItems int) ([]wireMsg, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return nil, false
	}
	out := make([]wireMsg, 0, maxItems)
	take := func(src *[]wireMsg) {
		for len(*src) > 0 && len(out) < maxItems {
			out = append(out, (*src)[0])
			*src = (*src)[1:]
		}
	}
	take(&q.ctrl)
	take(&q.input)
	take(&q.mic)
	take(&q.audio)
	// Recheck input between chunks, even for a multi-megabyte screenshot.
	if q.clip != nil && len(out) < maxItems {
		out = append(out, q.clip.next())
		if q.clip.remaining() == 0 {
			q.clip = nil
		} else {
			q.signal()
		}
	}
	return out, true
}

func (q *peerQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.clip = nil
	q.mu.Unlock()
	q.signal()
}
