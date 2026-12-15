// SPDX-License-Identifier: GPL-2.0-only

package desktopapp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"deskflow-go/internal/share"
	"deskflow-go/internal/transport"
)

type Config struct {
	Mode           string       `json:"mode"`
	Layout         share.Layout `json:"layout"`
	Listen         string       `json:"listen"`
	Server         string       `json:"server"`
	Name           string       `json:"name"`
	TrustedClients string       `json:"trustedClients"`
	TrustedServer  string       `json:"trustedServer"`
	Clipboard      bool         `json:"clipboard"`
}

func (cfg *Config) clean() error {
	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.Listen = strings.TrimSpace(cfg.Listen)
	cfg.Server = strings.TrimSpace(cfg.Server)
	pins := strings.FieldsFunc(cfg.TrustedClients, func(r rune) bool { return r == ',' || r == '\n' })
	for i := range pins {
		pins[i] = strings.TrimSpace(pins[i])
	}
	cfg.TrustedClients = strings.Join(pins, ",")
	cfg.TrustedServer = strings.TrimSpace(cfg.TrustedServer)
	if cfg.Mode != "host" && cfg.Mode != "client" {
		return errors.New("请选择工作模式")
	}
	return cfg.Layout.Validate()
}

func loadConfig(dir string) (Config, error) {
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		name, _ := os.Hostname()
		name = strings.ToLower(strings.TrimSpace(name))
		if !share.ValidName(name) || name == "laptop" {
			name = "main"
		}
		return Config{
			Mode: "host", Name: name, Listen: ":24800",
			Layout: share.Layout{Primary: name, Screens: map[string]share.Cell{name: {}, "laptop": {Column: 1}}},
		}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("读取桌面设置: %w", err)
	}
	return cfg, cfg.clean()
}

func saveConfig(dir string, cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "settings-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(append(data, '\n'))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "settings.json"))
}

func identity(dir, name string) (string, string, string, error) {
	cert, key := filepath.Join(dir, "identity.pem"), filepath.Join(dir, "identity.key")
	_, certErr := os.Stat(cert)
	_, keyErr := os.Stat(key)
	if errors.Is(certErr, os.ErrNotExist) && errors.Is(keyErr, os.ErrNotExist) {
		if err := transport.Generate(cert, key, name); err != nil {
			return "", "", "", err
		}
	} else if certErr != nil || keyErr != nil {
		return "", "", "", errors.Join(certErr, keyErr)
	}
	pin, err := transport.Fingerprint(cert)
	return cert, key, pin, err
}
