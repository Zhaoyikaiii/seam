<p align="center">
  <img src="cmd/seam/icon.png" width="88" height="88" alt="Seam App Icon" />
</p>

<h1 align="center">Seam</h1>

<p align="center">
  <a href="https://github.com/Zhaoyikaiii/seam/releases/latest"><img src="https://img.shields.io/github/v/release/Zhaoyikaiii/seam?style=flat-square&color=e11d48" alt="Latest Release" /></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux-18181b?style=flat-square" alt="Platform" />
  <img src="https://img.shields.io/badge/Go-0%20CGO-18181b?style=flat-square" alt="Go 0 CGO" />
</p>

**Use the same everyday shortcuts on Windows and Mac.** Copy text on Windows with `Ctrl+C`, move your pointer to the Mac, and paste with `Ctrl+V`. Press `Win+Shift+S` to capture part of the Mac screen, then paste the screenshot back on Windows.

Seam lets you share a keyboard and mouse across Windows, macOS, and Linux (X11) over a local network. You can also share trackpad gestures and audio. On the Mac, [WinKeys](#windows-shortcuts-on-a-mac) translates familiar shortcuts like `Alt+Tab` for switching apps. The [shared clipboard](#shared-clipboard) syncs text and images both ways between Windows and Mac.

> [!NOTE]
> **Tested on a Windows laptop and a Mac mini.** Most everyday shortcuts and cross-device tasks worked as expected. Some apps handle shortcuts differently, and Windows can intercept certain key combinations before they reach the Mac.

<details>
<summary>中文简介 · 在 Windows 和 Mac 之间沿用同一套快捷键</summary>

两台电脑都开启「共享剪贴板」后，在 Windows 上按 `Ctrl+C` 复制，把鼠标移到 Mac 上，按 `Ctrl+V` 就能粘贴。也可以在 Mac 上按 `Win+Shift+S` 截图，再切回 Windows 粘贴。

切换应用时，两边都用 `Alt+Tab`。想找应用或文件，单按 `Win` 就能在 Windows 上打开开始菜单，在 Mac 上打开聚焦搜索。

**已在 Windows 笔记本和 Mac mini 之间进行实机测试，大部分常用快捷键和跨屏操作都能正常使用。** 个别应用有自己的快捷键设置，部分组合键也可能被 Windows 提前拦截。

在 Seam 命令面板搜索「WinKeys」，即可在 Mac 上[逐项配置快捷键](cmd/winkeys/README.md)。默认只转换 Seam 转发的按键。

</details>

## Screenshots

<p align="center">
  <img src="docs/screenshots/command-palette.png" width="380" alt="Command Palette &amp; Live Layout Preview" />
  &nbsp;&nbsp;
  <img src="docs/screenshots/layout.png" width="380" alt="Proportional 2D Screen Arrangement" />
</p>

<p align="center">
  <img src="docs/screenshots/routing.png" width="380" alt="Pointer, Keyboard, Audio &amp; Touchpad Gesture Routing" />
  &nbsp;&nbsp;
  <img src="docs/screenshots/keymap.png" width="380" alt="Global Summon Key &amp; Leader Keymap" />
</p>

## Install

The v0.3.2 release predates WinKeys and image sharing. To try both features, [build this branch](#development--build) for both computers.

Seam is an open-source, community-signed desktop app (ad-hoc signed on macOS by default, with GitHub Build Provenance attestations and `SHA256SUMS.txt` on every release). Using the one-line installer or Homebrew clears quarantine flags automatically and verifies SHA-256 checksums.

### macOS (Apple Silicon)

**One-line install** (downloads latest release, verifies SHA-256, installs to `/Applications/Seam.app`, verifies code signature, and clears quarantine):

```sh
curl -fsSL https://raw.githubusercontent.com/Zhaoyikaiii/seam/master/scripts/install.sh | sh
```

**Or via Homebrew:**

```sh
brew tap Zhaoyikaiii/seam https://github.com/Zhaoyikaiii/seam
brew install --cask --no-quarantine seam
```

*(On first launch, grant **Accessibility** permission in **System Settings → Privacy & Security → Accessibility** so Seam can capture and forward pointer/keyboard events.)*

To send Mac audio, select the paired computer as the audio target and allow Seam to record system audio in System Settings → Privacy & Security → Screen & System Audio Recording. A locally re-signed build may need fresh Accessibility and Input Monitoring grants. Reopen Seam after granting access. Leave source muting off until you hear the test sound at the destination.

### Windows (x64)

**One-line PowerShell install** (downloads latest release, verifies SHA-256, installs to `%LOCALAPPDATA%\Programs\Seam`, unblocks the binary, and creates a Start Menu shortcut):

```powershell
irm https://raw.githubusercontent.com/Zhaoyikaiii/seam/master/scripts/install.ps1 | iex
```

*(Uses the system Microsoft Edge WebView2 Runtime, pre-installed on Windows 11.)*

<details>
<summary>Manual ZIP download &amp; provenance verification</summary>

Download from [GitHub Releases](https://github.com/Zhaoyikaiii/seam/releases/latest):

- **macOS**: Unzip `Seam-*-macOS-arm64.zip`, move `Seam.app` to `/Applications`, and run once:
  ```sh
  xattr -dr com.apple.quarantine "/Applications/Seam.app"
  ```
- **Windows**: Unzip `Seam-*-Windows-x64.zip` and run `Seam.exe`. On first launch, click **More info → Run anyway** in Windows SmartScreen.
- **Verify build provenance** (signed via GitHub Actions Sigstore attestation):
  ```sh
  gh attestation verify Seam-*-macOS-arm64.zip --repo Zhaoyikaiii/seam
  ```

</details>

## Features

### Unified Keyboard-First Panel
- Single fixed-size (`780 × 520`) frameless dark window across all views (Command Palette, Routing & Profiles, Keymap, Screen Layout, Nearby Devices, and Activity & Updates) with auto-hide to tray on focus loss.
- Global toggle via **`Ctrl + Alt + Space`** (Windows / Linux) or **`⌘ + ⌥ + Space`** (macOS) — customizable in **Keymap**, with instant keyboard navigation across views via **`Tab` / `Shift + Tab`** and **`Ctrl + 1`–`5`** / **`⌘ + 1`–`5`**.
- Built-in **English / Chinese (`EN / 中`)** switching located in the settings footer or searchable directly inside the command palette.

### Zero-Config LAN Discovery & 1-Click Pairing
- Automatically starts an mTLS listener (default port `24800`, with automatic fallback if occupied) and UDP LAN discovery (multicast + subnet broadcast) on launch—no manual Host/Client roles, IP entry, or 64-character fingerprint copying required.
- Click **Connect** on any discovered nearby device (or trigger it directly from the command palette); the remote computer displays an incoming approval banner with a matching **6-digit verification code**.
- Clicking **Accept & Link** pins the mTLS certificate fingerprint on both sides, adds the real device and its live resolution to the screen layout automatically, and opens a live bidirectional encrypted link.
- Includes a collapsible manual `IP:Port` connection fallback for cross-subnet or broadcast-restricted networks.

### Flexible Pointer, Keyboard, Touchpad Gestures & Audio Routing
- **Pointer (Mouse / Trackpad)**: With **Any Device** selected on updated Windows and macOS peers, the first mouse or trackpad you move chooses the active screen. Switch devices and the cursor continues from its last position. During continuous movement the active device keeps control until it pauses for 60 ms. Dragging keeps control until button release. You can also choose one source or lock the pointer to a screen. Older peers retain their original edge-crossing behavior.
- **Keyboard Follow**: Any connected computer's keyboard automatically types into whichever screen the cursor is currently on, kept in sync across peers via live focus updates (`MFOC`).
- **Touchpad gestures** follow the screen under the cursor. Two-finger scrolling works independently of the swipe switch. Three- and four-finger swipes share the same directional mappings and leave pointer ownership unchanged. Leave **Handle Local** off when using your system's own local gestures.
- On supported Windows 11 Precision Touchpads, Seam temporarily takes foreground focus while both pointer and keyboard are routed to a peer with swipe forwarding enabled. This lets Seam claim three- and four-finger swipes without changing Windows preferences. It returns focus to the previous window when control comes back, unless another window has taken focus.
- **Low-Latency Audio Convergence**: Streams 48 kHz stereo 10 ms PCM audio over LAN and mixes multiple sources into a single target computer's speakers/headphones, with optional source muting to prevent echo.
- **Built-in Tag-Based Self-Updater**: Checks GitHub release tags without API rate limits, verifies `SHA256SUMS.txt`, and supports 1-click latest or custom-tag in-place updates on macOS & Windows.
- **Saved Profiles**: Save pointer, keyboard, and audio combinations as named profiles and switch live without disconnecting.

### Leader Key Sequences & Custom Commands
- Configure any **Leader key** (defaults to `Ctrl + Alt + L` on Windows / Linux and `⌘ + ⌥ + L` on macOS, customizable via the built-in key recorder) and timeout.
- Bind arbitrary multi-key Leader sequences (e.g. `Leader m r`, `Leader a l`, `Leader a t`) or direct global hotkeys to routing actions, saved profiles, or screen layouts.
- Reorder and pin custom commands to control their exact order in the command palette, with a live **Which-Key HUD** showing available follow-up keys during Leader mode.
- **`Ctrl + Alt + F12`** / **`⌘ + ⌥ + F12`** always reclaims full local control immediately.

### Proportional Screen Layout & Live Preview
- Arrange displays proportionally to their real resolutions (e.g. 4K next to 2K or 1080p) by dragging smoothly along edges with magnetic Top / Center / Bottom alignment guides in the **Layout** tab.
- Edge crossing only triggers along the actual touching edge segment with 1:1 coordinate mapping, and layout updates sync live across connected peers (`MLAY`).
- Selecting any saved layout in the command palette displays a proportional split-pane topology preview with highlighted crossing edges before switching with **`Enter`**.

## Shortcuts

These shortcuts control Seam itself. The panel shows the shortcuts for your operating system. For shortcuts in your apps, see [Windows shortcuts on a Mac](#windows-shortcuts-on-a-mac).

| Windows / Linux | macOS | Action |
| --- | --- | --- |
| `Ctrl + Alt + Space` *(customizable)* | `⌘ + ⌥ + Space` *(customizable)* | Toggle the command palette globally |
| `Ctrl + Alt + L` *(customizable)* | `⌘ + ⌥ + L` *(customizable)* | Trigger **Leader** mode, followed by any configured key sequence |
| `Ctrl + Alt + F12` | `⌘ + ⌥ + F12` | Emergency reclaim of pointer and keyboard to local machine |
| `↑` / `↓` & `Enter` | `↑` / `↓` & `Enter` | Navigate, preview, and execute commands |
| `Tab` / `Shift + Tab` | `Tab` / `Shift + Tab` | Cycle workspace tabs (`Ctrl + Tab` works inside text inputs) |
| `Ctrl + 1` – `Ctrl + 5` | `⌘ + 1` – `⌘ + 5` | Jump to Routing / Keymap / Layout / Devices / Activity |
| `Ctrl + K` | `⌘ + K` | Focus or return to command search |
| `Ctrl + S` | `⌘ + S` | Save layout or configuration changes |
| `Esc` | `Esc` | Clear search, return to command palette, or hide panel |

### Windows shortcuts on a Mac

[WinKeys](cmd/winkeys/README.md) runs inside Seam on the Mac. It translates shortcuts sent through Seam by default, so the keyboard connected directly to your Mac keeps its usual behavior.

1. On the Mac, allow **Seam** in **System Settings → Privacy & Security → Accessibility**. WinKeys uses the same permission. Quit any older standalone copy of WinKeys.
2. Pair the computers and set the keyboard target to **Follow Pointer**. Enable **Shared Clipboard** on both computers to copy text and images between them.
3. Move your pointer to the Mac and use the shortcuts below. To customize them, search for **WinKeys** in Seam’s command palette on either paired computer. The checklist opens on the Mac.

You can toggle shortcuts individually, include the Mac’s own keyboard, or turn off **随 Seam 启动** to start WinKeys manually. Seam skips its older shortcut mapping when the Mac has WinKeys.

| Physical keys | Result on the Mac |
| --- | --- |
| `Ctrl + C / V / X / A` | Copy, paste, cut or select all |
| `Ctrl + Z / Y` | Undo or redo (`⌘Z` / `⇧⌘Z`) |
| `Ctrl + B / D / F / G / I / K / L / N / O / P / R / S / T / U / W`, digits, `+`, `=`, `-` | Corresponding Command shortcut, preserving Shift |
| `Ctrl + ← / → / Backspace / Delete` | Move or delete by word using Option |
| `Alt + Tab` or `Alt + Shift + Tab` | Switch apps forward or backward. Hold Alt (Option) and tap Tab repeatedly, then release Alt to select. |
| Tap `Win` (or `⌘` with local mapping enabled) | Open Spotlight by default. WinKeys preserves previously saved tap actions. |
| `Win + Shift + S` | Select a region and copy the screenshot to the clipboard. |
| `Win + Space` / `Win + Tab` | Switch input sources or open Mission Control, respectively. |

To use Stage Manager instead, select it as the tap action in WinKeys. If Control Center is unavailable, assign **Control + Option + Command + S** to Stage Manager in macOS Keyboard Shortcuts and select the custom shortcut in WinKeys.

Shortcut behavior depends on the active app. In supported terminals, WinKeys preserves `Ctrl+C` for interrupt and maps `Ctrl+Shift+C` to copy by default.

For older builds without WinKeys, the legacy setting in `settings.json` is `"macShortcuts": { "enabled": true, "winTap": "stage_manager" }` inside `keymap`. Other legacy tap values are `"mission_control"` and `"none"`.

## Shared Clipboard

Enable **Shared Clipboard** on both computers. With one connected Windows or macOS peer running this version, new text and images sync in both directions over the paired connection, even when the pointer stays on one screen. Paste a Mac screenshot into a Windows app that accepts images, or copy a Windows Snipping Tool capture and paste it on the Mac.

Seam shares plain UTF-8 text up to 64 KiB and images up to 32 MiB as PNG (up to 33,554,432 pixels). It skips file copies. With multiple peers, cross a screen edge to select the destination. Linux and older versions retain text sharing on screen changes.

## Development & Build

Seam is built with Go, React, and MyGo. Building it requires **Go 1.27+** and **Node.js 22+**. Windows desktop builds use WebView2. On macOS, install the Xcode Command Line Tools to build WinKeys.

If you have [Just](https://github.com/casey/just) installed, run the following commands from the repository root.

```powershell
# Install Go and frontend dependencies
just setup

# Start desktop app in dev mode (MyGo + Vite HMR)
just dev

# Regenerate Go -> TypeScript RPC bindings
just generate

# Build desktop app into bin/seam/
just build

# Run Go tests, go vet, and frontend build
just check
```

To build without `just`, run these commands on each computer. On the Mac, complete the packaging step below to include WinKeys.

```powershell
npm --prefix frontend ci
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 generate
npm --prefix frontend run build
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 build -skip-build-command -skip-installer -skip-dmg
```

### Packaging WinKeys on macOS

`just build` and the release workflow both include WinKeys on macOS. If you built with MyGo directly on Apple Silicon, run the following command before opening Seam.

```sh
bash cmd/winkeys/embed.sh bin/seam/darwin-arm64/Seam.app
```

The script runs the shortcut tests, builds and signs the Swift library, signs the containing app and verifies both signatures. Use the same Developer ID signing identity across updates. With ad hoc signatures macOS may request permission again after each rebuild. See [Apple TN3127](https://developer.apple.com/documentation/technotes/tn3127-inside-code-signing-requirements/).

## Platform Support

- **Windows**: Pure Go low-level input hooks (`WH_MOUSE_LL` / `WH_KEYBOARD_LL`), Raw Input Precision Touchpad HID gestures, `SendInput`, WASAPI Loopback audio capture, and `waveOut` mixed playback (zero CGO).
- **macOS**: Pure Go (`purego`) CoreGraphics `CGEventTap` / `CGEventPost`, `MultitouchSupport` multi-finger gestures, AppKit `NSPasteboard` clipboard, and AudioToolbox `AudioQueue` playback (zero CGO; requires Accessibility / Input Monitoring permissions; Core Audio Process Tap capture on macOS 14.2+).
- **Linux (X11)**: Pure Go `xgb` / `XTEST` split pointer/keyboard capture and injection with `CLIPBOARD` sync.
- **Legacy CLI (`cmd/seam-cli`)**: Retained for compatibility with Deskflow / Barrier 1.6–1.8 CLI server/client workflows (`just build-cli`).

## Verification

```sh
go vet ./...
go test -race ./...
npm --prefix frontend run build
```

For a paired Mac running an older release, see [optional LAN audio setup](docs/lan-audio.md).
