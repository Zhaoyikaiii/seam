// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"testing"

	"seam/internal/desktop"
	"seam/internal/protocol"
)

func TestWindowsShortcutsFollowKeyboardTarget(t *testing.T) {
	r := DefaultRouting("pc", "mac")
	r.Keyboard.Target = "mac"
	r.Pointer.Target = "pc"
	r.Audio.Enabled = false
	n := NewNode(Options{LocalName: "pc", Device: newFakeDesktop(), Routing: r, AudioEngine: &fakeAudio{}})
	p := &remotePeer{info: PeerInfo{Name: "mac", OS: "darwin"}, queue: newPeerQueue()}
	n.peers["mac"] = p
	drain := func() []protocol.Event {
		t.Helper()
		var events []protocol.Event
		msgs, _ := p.queue.popBatch(32)
		for _, msg := range msgs {
			if msg.code == codeKeyboard {
				e, err := decodeEventBody(msg.body)
				if err != nil {
					t.Fatal(err)
				}
				events = append(events, e)
			}
		}
		return events
	}

	km := DefaultKeymap("pc", "mac")
	for _, tc := range []struct {
		os      string
		enabled bool
		mods    uint16
	}{
		{"darwin", false, protocol.Control},
		{"windows", true, protocol.Control},
		{"linux", true, protocol.Control},
		{"darwin", true, protocol.Super},
	} {
		p.info.OS = tc.os
		km.MacShortcuts.Enabled = tc.enabled
		n.SetKeymap(km)
		for _, kind := range []protocol.Kind{protocol.KeyDown, protocol.KeyUp} {
			n.handleInput(protocol.Event{Kind: kind, Key: 'c', ID: 67, Mods: protocol.Control})
		}
		if got := drain(); len(got) != 2 || got[0].Mods != tc.mods || got[1].Mods != tc.mods {
			t.Fatalf("target %+v: %+v", tc, got)
		}
	}

	// WinKeys must see the original Ctrl chord, even with legacy mapping enabled.
	p.info.WinKeys = true
	for _, kind := range []protocol.Kind{protocol.KeyDown, protocol.KeyUp} {
		n.handleInput(protocol.Event{Kind: kind, Key: 'c', ID: 67, Mods: protocol.Control})
	}
	if got := drain(); len(got) != 2 || got[0].Mods != protocol.Control || got[1].Mods != protocol.Control {
		t.Fatalf("remapped twice: %+v", got)
	}
	p.info.WinKeys = false

	// Keymap updates must not leave a synthetic Command down on the peer.
	n.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: 0xefe9, ID: 164, Mods: protocol.Alt})
	n.handleInput(protocol.Event{Kind: protocol.KeyDown, Key: 0xef09, ID: 9, Mods: protocol.Alt})
	km.MacShortcuts.Enabled = false
	n.SetKeymap(km)
	got := drain()
	if len(got) != 4 || got[1].Key != 0xefeb || got[2].Mods != protocol.Super ||
		got[3].Kind != protocol.KeyUp || got[3].ID != got[1].ID || got[3].Mods != 0 {
		t.Fatalf("switch interrupted by settings change: %+v", got)
	}
	n.handleInput(protocol.Event{Kind: protocol.KeyUp, Key: 0xef09, ID: 9, Mods: protocol.Alt})
	n.handleInput(protocol.Event{Kind: protocol.KeyUp, Key: 0xefe9, ID: 164})
	drain()

	// Seam's own hotkeys run first. Win+K is still a chord if K was consumed.
	km.MacShortcuts = desktop.MacShortcuts{Enabled: true, WinTap: desktop.WinTapMissionControl}
	km.Bindings = []KeyBinding{{Mode: BindModeChord, Sequence: "Win+K", Action: ActionToggleAudio}}
	n.SetKeymap(km)
	win := protocol.Event{Kind: protocol.KeyDown, ID: 91, Key: 0xefeb, Mods: protocol.Super}
	winUp := protocol.Event{Kind: protocol.KeyUp, ID: 91, Key: 0xefeb}
	n.handleInput(win)
	if !n.handleInput(protocol.Event{Kind: protocol.KeyDown, ID: 75, Key: 'k', Mods: protocol.Super}).Consume {
		t.Fatal("Seam hotkey lost priority")
	}
	n.handleInput(winUp)
	if got := drain(); len(got) != 2 || got[0] != win || got[1] != winUp {
		t.Fatalf("consumed hotkey triggered an action: %+v", got)
	}
	n.handleInput(win)
	n.handleInput(winUp)
	if got := drain(); len(got) != 4 || got[2].Key != 0xef52 || got[2].Mods != protocol.Control {
		t.Fatalf("Win tap did not follow the keyboard: %+v", got)
	}
	n.handleInput(win)
	r.Keyboard.Source = RouteOff
	n.SetRouting(r)
	r.Keyboard.Source = RouteAny
	n.SetRouting(r)
	n.handleInput(winUp)
	if got := drain(); len(got) != 3 || got[1].Kind != protocol.Leave || got[2] != winUp {
		t.Fatalf("stale tap survived capture loss: %+v", got)
	}
}
