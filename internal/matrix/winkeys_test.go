// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"testing"

	"seam/internal/desktop"
)

func TestWinKeysCommandScope(t *testing.T) {
	n := NewNode(Options{LocalName: "pc", Device: newFakeDesktop(), AudioEngine: &fakeAudio{}})
	if err := n.RequestWinKeys("mac"); err == nil {
		t.Fatal("missing peer accepted")
	}
	peer := &remotePeer{queue: newPeerQueue(), info: PeerInfo{OS: "darwin", Name: "mac"}}
	n.peers["mac"] = peer
	if err := n.RequestWinKeys("mac"); err == nil {
		t.Fatal("legacy peer accepted")
	}
	peer.info.WinKeys = true
	if err := n.RequestWinKeys("mac"); err == nil {
		t.Fatal("unauthenticated peer accepted")
	}
	peer.fingerprint = "test"
	peer.info.OS = "windows"
	if err := n.RequestWinKeys("mac"); err == nil {
		t.Fatal("non-mac accepted")
	}
	peer.info.OS = "darwin"
	if err := n.RequestWinKeys("mac"); err != nil {
		t.Fatal(err)
	}
	msgs, _ := peer.queue.popBatch(4)
	if len(msgs) != 1 || msgs[0].code != codeWinKeys || len(msgs[0].body) != 0 {
		t.Fatal("expected one empty WinKeys request")
	}
	peer.queue.close()
	if n.RequestWinKeys("mac") == nil {
		t.Fatal("closed session accepted")
	}
}

func TestWinKeysSkipsLocalLegacyMapping(t *testing.T) {
	n := NewNode(Options{LocalName: "mac", Device: newFakeDesktop(), AudioEngine: &fakeAudio{}, Keymap: Keymap{MacShortcuts: desktop.MacShortcuts{Enabled: true}}, Observer: Observer{OnWinKeys: func(string) {}}})
	if n.decisionLocked().MacShortcuts.Enabled || !n.keymap.MacShortcuts.Enabled {
		t.Fatal("expected legacy mapping suspended but preserved")
	}
}
