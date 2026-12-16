// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"encoding/binary"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

// No capture required. Inspect the native description, including its mute
// policy and the process object that will be excluded from the mix.
func TestSystemTapExcludesMicrophoneOutput(t *testing.T) {
	if loadDarwinAudio() != nil || !hasProcessTap {
		t.Skip("process taps unavailable")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	sel := objc.RegisterName
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(sel("new"))
	defer pool.Send(sel("drain"))
	for _, mute := range []bool{false, true} {
		desc, err := systemTapDescription(mute)
		if err != nil {
			t.Fatal(err)
		}
		defer desc.Send(sel("release"))
		id, err := audioProcessID()
		if err != nil {
			t.Fatal(err)
		}
		excluded := desc.Send(sel("processes"))
		if desc.Send(sel("isExclusive")) == 0 || excluded.Send(sel("count")) != 1 ||
			uint32(excluded.Send(sel("firstObject")).Send(sel("unsignedIntValue"))) != id {
			t.Fatal("global tap would intercept Seam's own virtual microphone output")
		}
		if (desc.Send(sel("isMuted")) == 2) != mute {
			t.Fatal("unexpected mute policy")
		}
	}
}

func TestTapStream(t *testing.T) {
	for _, tc := range []struct {
		name   string
		rate   int
		planar bool
	}{
		{"interleaved", 48000, false}, {"planar", 48000, true}, {"upsample", 44100, true}, {"downsample", 96000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tapStream{rate: float64(tc.rate), frames: make(chan [FrameBytes]byte, 2)}
			// 用不对齐的分块验证相位和不足一帧的样本都能跨回调保留。
			for _, n := range []int{17, tc.rate/50 - 17} {
				data := make([]float32, n*2)
				a := tapBuffers{count: 1}
				a.buffers[0] = tapBuffer{2, uint32(n * 8), &data[0]}
				if tc.planar {
					a.count = 2
					a.buffers[0] = tapBuffer{1, uint32(n * 4), &data[0]}
					a.buffers[1] = tapBuffer{1, uint32(n * 4), &data[n]}
				}
				for i := 0; i < n; i++ {
					if tc.planar {
						data[i], data[n+i] = 1.2, -0.5
					} else {
						data[2*i], data[2*i+1] = 1.2, -0.5
					}
				}
				s.consume(&a)
			}
			if len(s.frames) != 2 || s.offset != 0 {
				t.Fatalf("frames=%d offset=%d", len(s.frames), s.offset)
			}
			close(s.frames)
			for f := range s.frames {
				for i := 0; i < FrameBytes; i += 4 {
					if binary.LittleEndian.Uint32(f[i:]) != 0xc0007fff {
						t.Fatalf("stereo sample %x", f[i:i+4])
					}
				}
			}
		})
	}
}

// 仅在手动授权的 Mac 上执行；不保存或发送音频。
func TestSystemTap(t *testing.T) {
	if os.Getenv("SEAM_TEST_AUDIO") != "1" {
		t.Skip("set SEAM_TEST_AUDIO=1 to test a live system tap")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	count := 0
	var peak float32
	err := NewEngine().Capture(ctx, false, func(frame []byte) {
		count++
		peak = max(peak, RMSLevel(frame))
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("frames=%d peak=%f", count, peak)
	if count == 0 {
		t.Fatal("no audio callbacks")
	}
	if peak == 0 {
		t.Fatal("only silence: play audio during the test and verify system audio permission")
	}
}
