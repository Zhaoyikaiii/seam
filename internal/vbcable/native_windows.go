// SPDX-License-Identifier: GPL-2.0-only

package vbcable

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func message(text string, flags uint32) bool {
	const idYes = 6
	result, err := windows.MessageBox(0, windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr("Seam · VB-CABLE"),
		flags|windows.MB_SETFOREGROUND|windows.MB_TOPMOST)
	return err == nil && result == idYes
}

func verifySignature(path string) error {
	info := windows.WinTrustFileInfo{
		Size:     uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})),
		FilePath: windows.StringToUTF16Ptr(path),
	}
	data := windows.WinTrustData{
		Size:     uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice: windows.WTD_UI_NONE, UnionChoice: windows.WTD_CHOICE_FILE,
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info),
	}
	verify := func() error {
		return windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	}
	err := verify()
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	_ = verify()
	return err
}

// SHELLEXECUTEINFOW. ShellExecuteExW returns a process handle so we can
// wait for the actual vendor installer, including any Windows prompts.
type shellExecuteInfo struct {
	size, mask                        uint32
	window                            windows.HWND
	verb, file, parameters, directory *uint16
	show                              int32
	instance, idList                  uintptr
	class                             *uint16
	classKey                          windows.Handle
	hotKey                            uint32
	icon                              uintptr
	process                           windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func runInstaller(exe string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	if err == nil || errors.Is(err, syscall.Errno(1)) { // S_OK or S_FALSE
		defer windows.CoUninitialize()
	}
	info := shellExecuteInfo{
		size:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		mask:       0x40 | 0x100, // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC
		verb:       windows.StringToUTF16Ptr("runas"),
		file:       windows.StringToUTF16Ptr(exe),
		directory:  windows.StringToUTF16Ptr(filepath.Dir(exe)),
		parameters: windows.StringToUTF16Ptr("-i -h"),
		show:       windows.SW_SHOWNORMAL,
	}
	ok, _, callErr := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return callErr
	}
	if info.process == 0 {
		return errors.New("VB-CABLE setup did not return a process handle")
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code != 0 && code != 3010 { // ERROR_SUCCESS_REBOOT_REQUIRED
		return fmt.Errorf("VB-CABLE setup exit code %d", code)
	}
	return nil
}

func restartWindows() error {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	// A positive /t implies /f. Keep the normal unsaved-work prompts.
	cmd := exec.Command(filepath.Join(system, "shutdown.exe"), "/r", "/t", "0")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
