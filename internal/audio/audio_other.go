//go:build !windows && !darwin

// SPDX-License-Identifier: GPL-2.0-only

package audio

import "context"

type noopEngine struct{}

func NewEngine() Engine { return noopEngine{} }

func Probe() Capabilities {
	return Capabilities{
		Capture: false,
		Render:  false,
		Note:    "当前平台暂未启用原生音频引擎",
	}
}

func (noopEngine) Capture(context.Context, bool, func([]byte)) error { return ErrUnsupported }
func (noopEngine) Render(context.Context, *Mixer) error              { return ErrUnsupported }
