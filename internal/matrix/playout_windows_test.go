// SPDX-License-Identifier: GPL-2.0-only

package matrix

import (
	"encoding/binary"
	"testing"
)

func syntheticPacket(seq int) lanPacket {
	b := []byte{}
	for _, lag := range []int{0, 3, 7, 12} {
		if seq >= lag {
			b = binary.BigEndian.AppendUint16(b, 1)
			b = append(b, byte(seq-lag))
		} else {
			b = append(b, 0, 0)
		}
	}
	return lanPacket{seq, b}
}
func TestLANPlayout(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop int
	}{
		{"normal", 0}, {"single", 1}, {"three", 3}, {"burst", 7}, {"long", 12},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var q playout
			want := 0
			for seq := 0; seq < 100; seq++ {
				if seq < 20 || seq >= 20+tc.drop {
					q.add(syntheticPacket(seq))
				}
				f, ok := q.take()
				if !ok || len(f.data) == 0 {
					continue
				}
				if int(f.data[0]) != want {
					t.Fatalf("got %d want %d", f.data[0], want)
				}
				want++
			}
			if want < 84 {
				t.Fatalf("only %d frames", want)
			}
		})
	}
}

func TestValidLANPair(t *testing.T) {
	for _, tc := range []struct {
		local, remote string
		want          bool
	}{
		{"10.0.0.1", "10.0.0.2", true},
		{"10.0.0.1", "10.0.0.1", false},
		{"10.0.0.1", "203.0.113.2", false},
		{"10.0.0.1", "100.64.0.1", false},
		{"", "", false},
	} {
		if validLANPair(tc.local, tc.remote) != tc.want {
			t.Errorf("unexpected LAN decision for %s and %s", tc.local, tc.remote)
		}
	}
}
