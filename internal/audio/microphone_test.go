// SPDX-License-Identifier: GPL-2.0-only

package audio

import "testing"

func TestMicrophoneInventory(t *testing.T) {
	probe, ok := NewEngine().(MicrophoneProbe)
	if !ok {
		t.Skip("no recording devices on this platform")
	}
	d := probe.MicrophoneDevices()
	t.Logf("microphone input %q, virtual output %q", d.Input, d.Output)
	if d.Input != "" && d.Input == d.Output {
		t.Fatal("virtual receiver also offered as a microphone")
	}
}
