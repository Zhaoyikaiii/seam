// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"context"
	"encoding/binary"
	"os"
	"testing"
	"time"
)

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
