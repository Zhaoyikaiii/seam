// SPDX-License-Identifier: GPL-2.0-only

// Package vbcable installs the optional, separately licensed VB-Audio driver.
package vbcable

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"seam/internal/audio"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Original standard edition, distributed intact. See NOTICE.md.
//
//go:embed VBCABLE_Driver_Pack46.zip
var driverZip []byte

const (
	driverHash = "bc44e8974191a5a2427d6c979e2dab08dbb09925f3f435dfa2f0ba3e45b6eb90"
	setupName  = "VBCABLE_Setup_x64.exe"
)

func Available() bool { return audio.CableAvailable() }

// Check the driver's service as well as the playback endpoint. A disabled
// endpoint or a pending reboot must not cause a second installation.
func registered() (bool, error) {
	if Available() {
		return true, nil
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\VBAudioVACMME`, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	k.Close()
	return true, nil
}

func unpack(data []byte, dir string) error {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != driverHash {
		return errors.New("VB-CABLE ZIP SHA-256 mismatch")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, entry := range z.File {
		if !entry.Mode().IsRegular() || !filepath.IsLocal(entry.Name) || entry.Name != filepath.Base(entry.Name) {
			return fmt.Errorf("unexpected VB-CABLE entry %q", entry.Name)
		}
		b, err := fs.ReadFile(z, entry.Name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, entry.Name), b, 0600); err != nil {
			return err
		}
	}
	return nil
}

func install() error {
	dir, err := os.MkdirTemp("", "seam-vbcable-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := unpack(driverZip, dir); err != nil {
		return err
	}
	exe := filepath.Join(dir, setupName)
	if err := verifySignature(exe); err != nil {
		return fmt.Errorf("VB-CABLE Authenticode: %w", err)
	}
	return audio.PreserveInstallDefaults(func() error { return runInstaller(exe) })
}

type wizard struct {
	zh               bool
	check            func() (bool, error)
	install, restart func() error
	dialog           func(text string, flags uint32) bool
}

func (w wizard) text(zh, en string) string {
	if w.zh {
		return zh
	}
	return en
}

func (w wizard) run() error {
	exists, err := w.check()
	if err != nil {
		return err
	}
	if exists {
		w.dialog(w.text(
			"已检测到 VB-CABLE，无需重复安装。若 CABLE Input 尚未出现，请重启 Windows 并检查声音设置。",
			"VB-CABLE is already installed. If CABLE Input is missing, restart Windows and check your sound settings.",
		), windows.MB_ICONINFORMATION)
		return nil
	}
	const ask = windows.MB_YESNO | windows.MB_DEFBUTTON2 | windows.MB_ICONWARNING
	if !w.dialog(w.text(
		"要安装 VB-Audio 的 VB-CABLE 虚拟声卡吗？\n\nSeam 将使用内置的官方安装包。Windows 会请求管理员权限。安装后会恢复原有的播放和录音设备。你可以立即或稍后重启。\n\nVB-CABLE 是捐赠软件，欢迎通过 www.vb-cable.com 支持作者。\n许可条款见 https://vb-audio.com/Services/licensing.htm\n\n选择“是”表示同意许可条款并继续安装。",
		"Install the VB-CABLE virtual audio driver from VB-Audio?\n\nSeam will run the bundled official installer. Windows will request administrator approval. Seam restores your playback and input defaults after setup. You can restart now or later.\n\nVB-CABLE is donationware. Contributions are welcome at www.vb-cable.com.\nSee https://vb-audio.com/Services/licensing.htm for terms.\n\nChoose Yes to accept the terms and install.",
	), ask) {
		return nil
	}
	if err := w.install(); err != nil {
		return err
	}
	exists, err = w.check()
	if err != nil {
		return err
	}
	if !exists {
		return errors.New(w.text("安装后未检测到 VB-CABLE，请检查驱动状态。", "VB-CABLE was not detected after setup. Check the driver status."))
	}
	if !w.dialog(w.text(
		"VB-CABLE 安装成功。现在重启 Windows 吗？\n\n请先保存工作。选择“否”可稍后手动重启。重启后打开 Seam，连接另一台电脑，在命令面板搜索「麦克风」并选择来源。",
		"VB-CABLE installed. Restart Windows now?\n\nSave your work first. Choose No to restart manually later. After restarting, open Seam, connect the other computer and search for microphone in the command palette.",
	), ask) {
		return nil
	}
	return w.restart()
}

// Run is shared by the local command palette and the standalone command.
// No peer-supplied paths, arguments or reboot options are accepted.
func Run(lang string) error {
	if lang == "" {
		if langs, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME); err == nil && len(langs) > 0 && strings.HasPrefix(langs[0], "zh") {
			lang = "zh"
		}
	}
	w := wizard{
		zh: lang == "zh", check: registered, install: install,
		restart: restartWindows, dialog: message,
	}
	mutex, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(`Local\Seam.VBCABLE.Setup`))
	if mutex != 0 {
		defer windows.CloseHandle(mutex)
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		message(w.text("VB-CABLE 安装程序已在运行。", "VB-CABLE setup is already running."), windows.MB_ICONINFORMATION)
		return nil
	}
	if err == nil {
		err = w.run()
	}
	if errors.Is(err, windows.ERROR_CANCELLED) {
		return nil
	}
	if err != nil {
		message(w.text("操作未完成，未重启 Windows。", "Setup did not finish. Windows was not restarted.")+"\n\n"+err.Error(), windows.MB_ICONERROR)
	}
	return err
}
