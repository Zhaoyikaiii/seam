// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"os"
	"testing"
	"time"
)

type fakeEndpoints struct {
	defaults [2][3]endpoint
	all      [2][]endpoint
	changes  int
}

func (f *fakeEndpoints) current(flow, role int) (endpoint, error) { return f.defaults[flow][role], nil }
func (f *fakeEndpoints) active(flow int) ([]endpoint, error)      { return f.all[flow], nil }
func (f *fakeEndpoints) set(id string, role int) error {
	for flow, devices := range f.all {
		for _, d := range devices {
			if d.ID == id {
				f.defaults[flow][role] = d
				f.changes++
				return nil
			}
		}
	}
	return ErrCableMissing
}

func TestDefaultAudioPreserved(t *testing.T) {
	speaker := endpoint{"s", "Speaker"}
	phones := endpoint{"h", "Headset"}
	mic := endpoint{"m", "Microphone"}
	usb := endpoint{"u", "USB microphone"}
	cable := endpoint{"c", "CABLE Output (VB-Audio Virtual Cable)"}
	virtual := endpoint{"v", "CABLE Input (VB-Audio Virtual Cable)"}
	extra := endpoint{"e", "CABLE In 16ch (VB-Audio Virtual Cable)"}
	f := &fakeEndpoints{defaults: [2][3]endpoint{{speaker, speaker, phones}, {mic, mic, usb}}, all: [2][]endpoint{{speaker, phones, virtual, extra}, {mic, usb, cable}}}
	before := f.defaults
	setup, err := planDefaults(f, true)
	if err != nil {
		t.Fatal(err)
	}
	f.defaults = [2][3]endpoint{{virtual, extra, virtual}, {cable, cable, cable}}
	if err = setup.apply(f, true); err != nil || f.defaults != before {
		t.Fatalf("setup: %+v %v", f, err)
	}
	active, err := planDefaults(f, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = active.apply(f, false); err != nil || f.defaults[playback] != before[playback] || f.defaults[recording] != [3]endpoint{cable, cable, cable} {
		t.Fatalf("active: %+v %v", f, err)
	}
	f.defaults[recording][1] = usb
	before[recording][1] = usb
	if err = active.apply(f, true); err != nil || f.defaults != before {
		t.Fatalf("manual override lost: %+v %v", f, err)
	}
	f.defaults[recording][0] = cable
	again, _ := planDefaults(f, false)
	_ = again.apply(f, false)
	_ = again.apply(f, true)
	if f.defaults[recording][0] != cable {
		t.Fatal("changed a pre-existing VB-CABLE default")
	}
}

func TestAudioEndpointInventory(t *testing.T) {
	err := withEndpoints(func(api endpointAPI) error {
		for flow := range 2 {
			for role := range 3 {
				if d, err := api.current(flow, role); err == nil {
					t.Logf("flow %d role %d: %s", flow, role, d.Name)
				}
			}
		}
		if CableAvailable() {
			p, err := planDefaults(api, false)
			if err != nil {
				t.Logf("capture unavailable: %v", err)
				return nil
			}
			t.Logf("receiver %s", p.CableID)
		}
		return nil
	})
	if err != nil {
		t.Skip(err)
	}
}

// This is deliberately opt-in: the test briefly changes the real default
// recording endpoint. It never opens a microphone or sends any sound.
func TestWindowsCableRestoresOnExit(t *testing.T) {
	if os.Getenv("SEAM_TEST_AUDIO_DEFAULTS") != "1" {
		t.Skip("set SEAM_TEST_AUDIO_DEFAULTS=1 to exercise Windows audio routing")
	}
	file, err := defaultsPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("existing audio session or recovery record")
	}
	read := func() (defaults [2][3]endpoint) {
		t.Helper()
		err := withEndpoints(func(api endpointAPI) error {
			for flow := range defaults {
				for role := range defaults[flow] {
					d, err := api.current(flow, role)
					if err != nil {
						return err
					}
					defaults[flow][role] = d
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	before := read()
	for _, d := range before[recording] {
		if isVBEndpoint(recording, d) {
			t.Skip("VB-CABLE is already the default input")
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	mixer := NewMixer()
	ready := make(chan struct{})
	done := make(chan struct{})
	var renderErr error
	go func() {
		defer close(done)
		renderErr = (winEngine{}).RenderMicrophone(ctx, mixer, func() { close(ready) })
	}()
	defer func() {
		cancel()
		<-done
		if renderErr != nil {
			t.Error(renderErr)
		}
		if read() != before {
			t.Error("Windows defaults did not return to their original values")
			if err := RestoreAudioDefaults(); err != nil {
				t.Error(err)
			}
		}
	}()
	select {
	case <-done:
		t.Fatal("receiver stopped before becoming ready")
	case <-ready:
	}
	if read() != before {
		t.Fatal("changed defaults without any audio frames")
	}
	mixer.PushMicrophone(make([]byte, MicFrameBytes))
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			t.Fatal("receiver stopped before switching")
		case <-ctx.Done():
			t.Fatal("timed out waiting for VB-CABLE")
		case <-tick.C:
			current := read()
			if current[playback] != before[playback] {
				t.Fatal("changed playback")
			}
			if isVBEndpoint(recording, current[recording][0]) &&
				isVBEndpoint(recording, current[recording][1]) &&
				isVBEndpoint(recording, current[recording][2]) {
				return
			}
		}
	}
}
