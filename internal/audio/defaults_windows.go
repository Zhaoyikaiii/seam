// SPDX-License-Identifier: GPL-2.0-only

package audio

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Each Windows role may have a different device. Snapshot all roles before
// writing any: Windows can link the Console and Multimedia defaults.
type defaultPlan struct {
	Before  [2][3]string
	CableID string // blank only during a first installation
	Created time.Time
}

func isVBEndpoint(flow int, d endpoint) bool {
	name := strings.ToLower(d.Name)
	if flow == recording {
		return name == "cable output (vb-audio virtual cable)"
	}
	return name == "cable input (vb-audio virtual cable)" || name == "cable in 16ch (vb-audio virtual cable)"
}

func planDefaults(api endpointAPI, install bool) (defaultPlan, error) {
	plan := defaultPlan{Created: time.Now()}
	if !install {
		devices, err := api.active(recording)
		if err != nil {
			return defaultPlan{}, err
		}
		for _, d := range devices {
			if isVBEndpoint(recording, d) {
				plan.CableID = d.ID
				break
			}
		}
		if plan.CableID == "" {
			return defaultPlan{}, ErrCableMissing
		}
	}
	for flow := range plan.Before {
		if !install && flow == playback {
			continue
		}
		for role := range plan.Before[flow] {
			if d, err := api.current(flow, role); err == nil && !isVBEndpoint(flow, d) {
				plan.Before[flow][role] = d.ID
			}
		}
	}
	return plan, nil
}

func (p defaultPlan) apply(api endpointAPI, restore bool) error {
	if !restore && p.CableID == "" {
		return errors.New("missing VB-CABLE endpoint")
	}
	var problems []error
	for flow, roles := range p.Before {
		if roles == [3]string{} || (flow == playback && p.CableID != "") {
			continue
		}
		devices, err := api.active(flow)
		if err != nil {
			return err
		}
		for role, original := range roles {
			if original == "" {
				continue
			}
			current, err := api.current(flow, role)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			target := p.CableID
			if restore {
				// Leave subsequent manual changes alone, including a new USB headset.
				if !isVBEndpoint(flow, current) || (p.CableID != "" && current.ID != p.CableID) {
					continue
				}
				target = original
			} else if current.ID != original {
				continue
			}
			if !slices.ContainsFunc(devices, func(d endpoint) bool { return d.ID == target }) {
				continue
			}
			if err := api.set(target, role); err != nil {
				problems = append(problems, err)
				continue
			}
			if d, err := api.current(flow, role); err != nil || d.ID != target {
				problems = append(problems, fmt.Errorf("Windows audio default did not change (flow %d role %d)", flow, role))
			}
		}
	}
	return errors.Join(problems...)
}

func defaultsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Seam", "audio-before-cable.json"), nil
}

func saveDefaults(install bool) (defaultPlan, error) {
	var p defaultPlan
	err := withEndpoints(func(api endpointAPI) error {
		var err error
		p, err = planDefaults(api, install)
		return err
	})
	if err != nil {
		return p, err
	}
	file, err := defaultsPath()
	if err != nil {
		return p, err
	}
	if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		return p, err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	return p, os.WriteFile(file, data, 0600)
}

// RestoreAudioDefaults also runs on startup to recover after an interrupted
// session or a driver installation that needed a reboot to create endpoints.
func RestoreAudioDefaults() error {
	file, err := defaultsPath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var p defaultPlan
	if err = json.Unmarshal(data, &p); err != nil {
		return err
	}
	if time.Since(p.Created) < 24*time.Hour {
		if p.CableID == "" && !CableAvailable() {
			return nil
		}
		if err = withEndpoints(func(api endpointAPI) error { return p.apply(api, true) }); err != nil {
			return err
		}
	}
	return os.Remove(file)
}

func PreserveInstallDefaults(install func() error) error {
	if _, err := saveDefaults(true); err != nil {
		return fmt.Errorf("save Windows audio defaults: %w", err)
	}
	err := install()
	if err != nil && !CableAvailable() {
		if file, e := defaultsPath(); e == nil {
			_ = os.Remove(file)
		}
		return err
	}
	return errors.Join(err, RestoreAudioDefaults())
}

func useCableInput() error {
	p, err := saveDefaults(false)
	if err != nil {
		return err
	}
	return withEndpoints(func(api endpointAPI) error { return p.apply(api, false) })
}
