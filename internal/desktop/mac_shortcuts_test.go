// SPDX-License-Identifier: GPL-2.0-only

package desktop

import (
	"slices"
	"testing"

	"seam/internal/protocol"
)

func TestMacControlShortcuts(t *testing.T) {
	for _, tc := range []struct{ key, mods, wantKey, wantMods uint16 }{
		{'c', protocol.Control, 'c', protocol.Super},
		{'V', protocol.Control, 'V', protocol.Super},
		{'S', protocol.Control | protocol.Shift, 'S', protocol.Super | protocol.Shift},
		{'y', protocol.Control, 'z', protocol.Super | protocol.Shift},
		{0xef51, protocol.Control | protocol.Shift, 0xef51, protocol.Alt | protocol.Shift},
		{0xef08, protocol.Control, 0xef08, protocol.Alt},
		{keyTab, protocol.Control, keyTab, protocol.Control},
		{' ', protocol.Control, ' ', protocol.Control},
		{'c', protocol.Control | protocol.Alt, 'c', protocol.Control | protocol.Alt},
		{'e', protocol.Alt, 'e', protocol.Alt},
		{'a', 0, 'a', 0},
	} {
		var state MacShortcutState
		for _, kind := range []protocol.Kind{protocol.KeyDown, protocol.KeyRepeat, protocol.KeyUp} {
			in := protocol.Event{Kind: kind, Key: tc.key, Mods: tc.mods, ID: 3, Count: 2}
			want := in
			want.Key, want.Mods = tc.wantKey, tc.wantMods
			var got []protocol.Event
			state.Map(in, MacShortcuts{Enabled: true}, func(e protocol.Event) { got = append(got, e) })
			if len(got) != 1 || got[0] != want {
				t.Fatalf("mapping %+v produced %+v, want %+v", in, got, want)
			}
		}
	}
}

func TestMacAltTabHoldsCommandUntilAltRelease(t *testing.T) {
	var state MacShortcutState
	var got []protocol.Event
	emit := func(e protocol.Event) { got = append(got, e) }
	cfg := MacShortcuts{Enabled: true}
	alt := protocol.Event{Kind: protocol.KeyDown, Key: 0xefe9, ID: 1, Mods: protocol.Alt}
	tab := protocol.Event{Kind: protocol.KeyDown, Key: keyTab, ID: 9, Mods: protocol.Alt}
	shift := protocol.Event{Kind: protocol.KeyDown, Key: 0xefe1, ID: 2, Mods: protocol.Shift | protocol.Alt}
	tabUp := tab
	tabUp.Kind = protocol.KeyUp
	back := tab
	back.Mods |= protocol.Shift
	repeat := back
	repeat.Kind, repeat.Count = protocol.KeyRepeat, 2
	altUp := protocol.Event{Kind: protocol.KeyUp, Key: alt.Key, ID: alt.ID, Mods: protocol.Shift}
	lastUp := tabUp
	lastUp.Mods = protocol.Shift
	for _, e := range []protocol.Event{alt, tab, tabUp, shift, back, repeat, altUp, lastUp} {
		state.Map(e, cfg, emit)
	}
	tab.Mods, tabUp.Mods = protocol.Super, protocol.Super
	shift.Mods, back.Mods, repeat.Mods = protocol.Super|protocol.Shift, protocol.Super|protocol.Shift, protocol.Super|protocol.Shift
	want := []protocol.Event{alt, switchCommand(protocol.KeyDown, protocol.Super), tab, tabUp, shift, back, repeat,
		switchCommand(protocol.KeyUp, protocol.Shift), altUp, lastUp}
	if !slices.Equal(got, want) {
		t.Fatalf("switcher sequence %+v, want %+v", got, want)
	}
	got = nil
	back.Mods = protocol.Alt | protocol.Shift
	state.Map(back, cfg, emit)
	state.Reset(emit)
	state.Reset(emit)
	if len(got) != 3 || got[0].Mods != protocol.Super|protocol.Shift || got[2] != switchCommand(protocol.KeyUp, 0) {
		t.Fatalf("reverse switch interrupted by focus change: %+v", got)
	}
}

func TestMacTapOnlyOnStandaloneRelease(t *testing.T) {
	for _, key := range []uint16{keyLeftWin, keyRightWin, keyLeftCommand, keyRightCommand} {
		down := protocol.Event{Kind: protocol.KeyDown, Key: key, Mods: protocol.Super, ID: 1}
		up := protocol.Event{Kind: protocol.KeyUp, Key: key, ID: 1}
		for _, tc := range []struct {
			cfg       MacShortcuts
			key, mods uint16
		}{
			{MacShortcuts{}, 0, 0},
			{MacShortcuts{Enabled: true, WinTap: WinTapNone}, 0, 0},
			{MacShortcuts{Enabled: true, WinTap: WinTapMissionControl}, 0xef52, protocol.Control},
			{MacShortcuts{Enabled: true, WinTap: WinTapStageManager}, 's', protocol.Control | protocol.Alt | protocol.Super},
		} {
			var state MacShortcutState
			var got []protocol.Event
			emit := func(e protocol.Event) { got = append(got, e) }
			state.Map(down, tc.cfg, emit)
			state.Map(up, tc.cfg, emit)
			want := []protocol.Event{down, up}
			if tc.key != 0 {
				want = append(want,
					protocol.Event{Kind: protocol.KeyDown, Key: tc.key, Mods: tc.mods, ID: tapActionID, Count: 1},
					protocol.Event{Kind: protocol.KeyUp, Key: tc.key, ID: tapActionID, Count: 1})
			}
			if !slices.Equal(got, want) {
				t.Fatalf("tap %#x with %+v: %+v", key, tc.cfg, got)
			}
			got = nil
			tab := protocol.Event{Kind: protocol.KeyDown, Key: keyTab, ID: 9, Mods: protocol.Super}
			state.Map(down, tc.cfg, emit)
			state.Map(tab, tc.cfg, emit)
			state.Map(up, tc.cfg, emit)
			state.Map(down, tc.cfg, emit)
			state.CancelTap()
			state.Map(up, tc.cfg, emit)
			if !slices.Equal(got, []protocol.Event{down, tab, up, down, up}) {
				t.Fatalf("Win chord or click triggered a tap: %+v", got)
			}
		}
	}
}
