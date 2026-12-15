// SPDX-License-Identifier: GPL-2.0-only

package discovery

import (
	"testing"
)

func TestPairCodeIsSymmetricAndSixDigits(t *testing.T) {
	a := "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"
	b := "11223344556677889900aabbccddeeff11223344556677889900aabbccddeeff"
	c1 := PairCode(a, b)
	c2 := PairCode(b, a)
	if c1 != c2 {
		t.Fatalf("pair code not symmetric: %q vs %q", c1, c2)
	}
	if len(c1) != 7 || c1[3] != '-' {
		t.Fatalf("unexpected pair code format: %q", c1)
	}
}
