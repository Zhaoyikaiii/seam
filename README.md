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
> **Windows ↔ macOS** — We tested Seam on a Windows laptop paired with a Mac mini. Most everyday shortcuts and cross-device tasks worked as expected.
>
> **Windows ↔ Linux (X11)** — We haven't tested this pairing on real hardware yet.

<details>
<summary>中文简介 · 在 Windows 和 Mac 之间沿用同一套快捷键</summary>

两台电脑都开启「共享剪贴板」后，在 Windows 上按 `Ctrl+C` 复制，把鼠标移到 Mac 上，按 `Ctrl+V` 就能粘贴。也可以在 Mac 上按 `Win+Shift+S` 截图，再切回 Windows 粘贴。

切换应用时，两边都用 `Alt+Tab`。想找应用或文件，单按 `Win` 就能在 Windows 上打开开始菜单，在 Mac 上打开聚焦搜索。

**已在 Windows 笔记本和 Mac mini 之间进行实机测试。** 大部分常用快捷键和跨屏操作都能正常使用。

**Windows 与 Linux（X11）之间的互联尚未进行实机测试。**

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

<details>
<summary>中文介绍 · 用键盘操作命令面板</summary>

在 Windows 或 Linux 上按 `Ctrl + Alt + 空格`，在 Mac 上按 `⌘ + ⌥ + 空格`，即可呼出 Seam。输入设备名或功能名，用方向键选择，按 `Enter` 执行。比如，输入 `WinKeys` 就能找到 Mac 的快捷键设置。

用 `Tab` 和 `Shift + Tab` 切换页面。在「快捷键」里可以更改唤起组合键，点击面板底部的 `EN / 中` 可以切换界面语言。在 Windows 和 Mac 上还可以搜索「检查更新」，查看新版本。

</details>

### Zero-Config LAN Discovery & 1-Click Pairing
- Automatically starts an mTLS listener (default port `24800`, with automatic fallback if occupied) and UDP LAN discovery (multicast + subnet broadcast) on launch—no manual Host/Client roles, IP entry, or 64-character fingerprint copying required.
- Click **Connect** on any discovered nearby device (or trigger it directly from the command palette); the remote computer displays an incoming approval banner with a matching **6-digit verification code**.
- Clicking **Accept & Link** pins the mTLS certificate fingerprint on both sides, adds the real device and its live resolution to the screen layout automatically, and opens a live bidirectional encrypted link.
- Includes a collapsible manual `IP:Port` connection fallback for cross-subnet or broadcast-restricted networks.

<details>
<summary>中文介绍 · 在局域网内发现并配对电脑</summary>

1. 在两台电脑上打开 Seam。在「附近设备」中找到另一台电脑，点击「发起连接」。
2. 核对两端显示的 6 位验证码。确认一致后，在另一台电脑上点击「接受并互联」。
3. Seam 会建立双向加密连接，并把对方的屏幕和分辨率加入布局。下次可直接选择「一键重连」。

如果列表里没有对方，可以手动输入对方的 `IP:端口`。默认端口是 `24800`，如被占用，请以对方界面显示的端口为准。

</details>

### Flexible Pointer, Keyboard, Touchpad Gestures & Audio Routing
- **Pointer (Mouse / Trackpad)**: With **Any Device** selected on updated Windows and macOS peers, the first mouse or trackpad you move chooses the active screen. Switch devices and the cursor continues from its last position. During continuous movement the active device keeps control until it pauses for 60 ms. Dragging keeps control until button release. You can also choose one source or lock the pointer to a screen. Older peers retain their original edge-crossing behavior.
- **Keyboard Follow**: Any connected computer's keyboard automatically types into whichever screen the cursor is currently on, kept in sync across peers via live focus updates (`MFOC`).
- **Touchpad gestures** follow the screen under the cursor. Two-finger scrolling works independently of the swipe switch. Three- and four-finger swipes share the same directional mappings and leave pointer ownership unchanged. Leave **Handle Local** off when using your system's own local gestures.
- On supported Windows 11 Precision Touchpads, Seam temporarily takes foreground focus while both pointer and keyboard are routed to a peer with swipe forwarding enabled. This lets Seam claim three- and four-finger swipes without changing Windows preferences. It returns focus to the previous window when control comes back, unless another window has taken focus.
- **Low-Latency Audio Convergence**: Streams 48 kHz stereo 10 ms PCM audio over LAN and mixes multiple sources into a single target computer's speakers/headphones, with optional source muting to prevent echo.
- **Built-in Tag-Based Self-Updater**: Checks GitHub release tags without API rate limits, verifies `SHA256SUMS.txt`, and supports 1-click latest or custom-tag in-place updates on macOS & Windows.
- **Saved Profiles**: Save pointer, keyboard, and audio combinations as named profiles and switch live without disconnecting.

<details>
<summary>中文介绍 · 分别设置鼠标、键盘、触控板和声音</summary>

可以用 Windows 笔记本的键盘和 Mac 的触控板操作两台电脑，再把声音集中到一副耳机里。在「路由与配置」中分别设置各项即可。

- 将指针来源设为「**任意设备**」，换用另一台电脑的鼠标或触控板时，指针会从原来的位置继续移动。拖拽时，控制权会保留到松开按键。
- 将键盘目标设为「**跟随指针**」，鼠标移到哪块屏幕，键盘就控制哪台电脑。也可以固定在某台电脑上。
- **三指和四指滑动**跟随指针所在的屏幕，共用一套方向设置。关闭滑动转发后，双指滚动仍可使用。
- 在「**声音汇聚输出**」中选择接有耳机或音箱的电脑。如果听到两边同时播放，可以开启「防回声静音」。

把常用组合存为配置方案后，就能从命令面板直接切换，无需断开连接。

</details>

### Share a microphone across screens

Pair two computers running this version of Seam. Search for **microphone** in the command palette and choose **Use the microphone on …**. Only connected computers with a detected input appear as sources. Selecting another computer's microphone asks for confirmation on that computer. Allow microphone access if the OS prompts.

The microphone follows the screen with the pointer. Keep the pointer on the receiving screen while dictating. The meter beside the source name shows the signal in the shared stream. A flat meter during speech is a reason to check the selected input and its mute switch. Switching back to the source pauses forwarding. **Stop sharing the microphone**, emergency reclaim, changing the source input or disconnecting ends the session. Sharing is off at launch and independent of speaker routing.

- **Receiving on Windows**. Search for **VB-CABLE** to run the bundled installer, or run `.\Seam.exe --install-vb-cable` in the app directory. Approve setup and choose when to restart. Seam saves the Windows playback and recording defaults before setup. During reception it switches only the default recording input to **CABLE Output** and restores the previous input when reception stops or Seam quits. It respects subsequent manual changes. In apps that ignore Windows defaults, choose **CABLE Output** directly.
- **Receiving on Mac**. Search for **BlackHole** to download and open the signed [BlackHole 2ch](https://existential.audio/blackhole/) installer. After installation, choose **BlackHole 2ch** as the input in your calling app. No virtual driver is required to send.

The Windows desktop app includes the unmodified standard [VB-CABLE package from VB-Audio](https://www.vb-cable.com/). VB-CABLE is donationware. Contributions are welcome. See [licensing and donations](https://vb-audio.com/Services/licensing.htm) and the [package notice](internal/vbcable/NOTICE.md). Seam checks the archive and installer signature before requesting administrator approval. If the driver is already registered, the command skips installation.

<details>
<summary>中文介绍 · 跨屏使用麦克风</summary>

两台电脑运行新版 Seam 并配对。在命令面板搜索「麦克风」，选择「使用某台电脑的麦克风」。只列出已连接且检测到输入设备的电脑。在另一端发起时，需要在麦克风所在电脑确认一次。系统提示时允许麦克风权限。

麦克风自动跟随指针所在的屏幕。听写时把指针留在接收端，回到来源电脑时会暂停转发。来源名称旁的电平条显示传输中的音量。如果说话时电平条不动，检查来源设备名称和麦克风的静音开关。选择「停止共享麦克风」、紧急收回、更换来源输入设备或断开连接都会结束共享。启动时默认不共享，扬声器路由单独设置。

- **Windows 接收**。搜索「安装麦克风」或「VB-CABLE」打开内置安装程序，也可在安装目录运行 `.\Seam.exe --install-vb-cable`。确认管理员权限后选择重启时间。Seam 在安装前记下默认播放和录音设备。实际接收时只将默认录音输入临时切到 **CABLE Output**，停止接收或退出时恢复之前的输入，保留中途手动做出的更改。没有跟随系统默认值的应用可单独选择 **CABLE Output**。
- **Mac 接收**。搜索「BlackHole」下载并打开已签名的 [BlackHole 2ch](https://existential.audio/blackhole/) 安装程序，安装后在通话应用中选用 **BlackHole 2ch**。只发送麦克风的电脑无需安装虚拟声卡。

Windows 版内置 [VB-Audio 官方 VB-CABLE](https://www.vb-cable.com/) 标准版原包。VB-CABLE 是捐赠软件，欢迎[捐赠支持或购买许可](https://vb-audio.com/Services/licensing.htm)。Seam 会校验安装包和安装程序签名，检测到已注册的驱动时跳过安装。

</details>

### Leader Key Sequences & Custom Commands
- Configure any **Leader key** (defaults to `Ctrl + Alt + L` on Windows / Linux and `⌘ + ⌥ + L` on macOS, customizable via the built-in key recorder) and timeout.
- Bind arbitrary multi-key Leader sequences (e.g. `Leader m r`, `Leader a l`, `Leader a t`) or direct global hotkeys to routing actions, saved profiles, or screen layouts.
- Reorder and pin custom commands to control their exact order in the command palette, with a live **Which-Key HUD** showing available follow-up keys during Leader mode.
- **`Ctrl + Alt + F12`** / **`⌘ + ⌥ + F12`** always reclaims full local control immediately.

<details>
<summary>中文介绍 · 用前导键执行常用命令</summary>

先按下并松开前导键，再依次按字母。Windows 和 Linux 默认用 `Ctrl + Alt + L`，Mac 默认用 `⌘ + ⌥ + L`。面板会提示接下来可以按哪些键。

| 按下前导键后 | 默认操作 |
| --- | --- |
| `M` → `A` | 允许任意设备的鼠标或触控板跨屏操作 |
| `A` → `L` | 将声音汇聚到本机 |
| `A` → `T` | 开启或关闭声音汇聚 |

在「快捷键」里可以修改按键顺序和等待时间，也可以给常用配置方案或屏幕布局绑定一个组合键。

</details>

### Proportional Screen Layout & Live Preview
- Arrange displays proportionally to their real resolutions (e.g. 4K next to 2K or 1080p) by dragging smoothly along edges with magnetic Top / Center / Bottom alignment guides in the **Layout** tab.
- Edge crossing only triggers along the actual touching edge segment with 1:1 coordinate mapping, and layout updates sync live across connected peers (`MLAY`).
- Selecting any saved layout in the command palette displays a proportional split-pane topology preview with highlighted crossing edges before switching with **`Enter`**.

<details>
<summary>中文介绍 · 按桌面上的实际位置排列屏幕</summary>

如果 Mac 显示器在笔记本上方，就在「屏幕布局」中把 Mac 拖到笔记本上方，让两块屏幕的边缘相接。指针只会从相接的那段边缘跨屏。两块屏幕宽度不同时，可以调整对齐位置，让指针从预期的位置进入另一块屏幕。

点击「存为常用位置」保存排列。以后在命令面板中选中布局即可预览跨屏位置，按 `Enter` 应用。

</details>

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

<details>
<summary>中文介绍 · 操作 Seam 和收回本机控制权</summary>

| 操作 | Windows / Linux | macOS |
| --- | --- | --- |
| 呼出或隐藏命令面板 | `Ctrl + Alt + 空格` | `⌘ + ⌥ + 空格` |
| 进入前导键模式 | `Ctrl + Alt + L` | `⌘ + ⌥ + L` |
| **立即收回本机键鼠控制权** | `Ctrl + Alt + F12` | `⌘ + ⌥ + F12` |
| 跳转到指定页面 | `Ctrl + 1` 至 `5` | `⌘ + 1` 至 `5` |
| 返回命令搜索 | `Ctrl + K` | `⌘ + K` |
| 保存布局或配置 | `Ctrl + S` | `⌘ + S` |

数字 1 到 5 依次对应「路由与配置」「快捷键」「屏幕布局」「附近设备」和「日志」。

</details>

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

Some apps handle shortcuts differently, and Windows can intercept certain key combinations before they reach the Mac. In supported terminals, WinKeys preserves `Ctrl+C` for interrupt and maps `Ctrl+Shift+C` to copy by default.

For older builds without WinKeys, the legacy setting in `settings.json` is `"macShortcuts": { "enabled": true, "winTap": "stage_manager" }` inside `keymap`. Other legacy tap values are `"mission_control"` and `"none"`.

<details>
<summary>中文介绍 · 在 Mac 上使用 Windows 快捷键</summary>

WinKeys 内置于 Mac 版 Seam。在 Mac「系统设置 → 隐私与安全性 → 辅助功能」中允许 Seam 即可。如果之前安装过独立版 WinKeys，请先退出独立版。

两台电脑互联后，在任一端的 Seam 命令面板搜索 `WinKeys`，即可在 Mac 上打开[快捷键清单](cmd/winkeys/README.md)。79 项规则可以逐项勾选，修改后立即生效并自动保存。默认只转换 Seam 转发的按键，勾选「包括本机键盘」后也会转换直接连接到 Mac 的键盘输入。

- 单按 `Win` 默认打开聚焦搜索。想切换台前调度，可在「窗口管理」中修改单按动作。
- 按住 `Alt` 连按 `Tab` 切换应用，松开 `Alt` 确认选择。加上 `Shift` 可以反向切换。
- `Win + 空格` 切换输入法，`Win + Tab` 打开调度中心，`Win + Shift + S` 截取选定区域到剪贴板。

部分组合键可能被 Windows 提前拦截，个别应用也有自己的快捷键。在支持的终端里，`Ctrl+C` 默认保留中断功能，复制请用 `Ctrl+Shift+C`。

</details>

## Shared Clipboard

Enable **Shared Clipboard** on both computers. With one connected Windows or macOS peer running this version, new text and images sync in both directions over the paired connection, even when the pointer stays on one screen. Paste a Mac screenshot into a Windows app that accepts images, or copy a Windows Snipping Tool capture and paste it on the Mac.

Seam shares plain UTF-8 text up to 64 KiB and images up to 32 MiB as PNG (up to 33,554,432 pixels). It skips file copies. With multiple peers, cross a screen edge to select the destination. Linux and older versions retain text sharing on screen changes.

<details>
<summary>中文介绍 · 在 Windows 和 Mac 之间复制文字和截图</summary>

两端都打开「共享剪贴板」。当 Windows 和 Mac 只连接彼此时，新复制的文字和图片会自动双向同步，鼠标停在原处也能传输。例如，在 Mac 上按 `Win + Shift + S` 框选截图，回到 Windows 后，就能在支持图片粘贴的应用里按 `Ctrl + V` 粘贴。

纯文本上限为 64 KiB。图片以 PNG 格式传输，大小不能超过 32 MiB，像素总数不能超过 33,554,432。请复制图片内容，直接复制图片文件不会传输。连接多台设备时，将指针移到目标屏幕来选择接收方。

</details>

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
