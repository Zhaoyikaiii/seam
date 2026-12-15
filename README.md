# Deskflow Go

A cross-platform peripheral routing and sharing tool built with Go, React, and MyGo. It provides a unified keyboard-first command palette for sharing pointers, keyboards, and system audio across Windows, macOS, and Linux (X11) devices on your local network.

## Features

### Unified Keyboard-First Panel
- Single fixed-size (`780 × 520`) frameless dark window across all views (Command Palette, Routing & Profiles, Keymap, Screen Layout, Nearby Devices, and Activity Log) with no window resizing jumps.
- Global toggle via **`Ctrl + Alt + Space`** (Windows / Linux) or **`⌘ + ⌥ + Space`** (macOS) — customizable in **Keymap**, with instant keyboard navigation across views via **`Tab` / `Shift + Tab`** and **`Ctrl + 1`–`5`** / **`⌘ + 1`–`5`**.
- Built-in **English / Chinese (`EN / 中`)** switching located in the settings footer or searchable directly inside the command palette.

### Zero-Config LAN Discovery & 1-Click Pairing
- Automatically starts an mTLS listener (default port `24800`, with automatic fallback if occupied) and UDP LAN discovery (multicast + subnet broadcast) on launch—no manual Host/Client roles, IP entry, or 64-character fingerprint copying required.
- Click **Connect** on any discovered nearby device (or trigger it directly from the command palette); the remote computer displays an incoming approval banner with a matching **6-digit verification code**.
- Clicking **Accept & Link** pins the mTLS certificate fingerprint on both sides, adds the device to the screen layout automatically, and opens a live bidirectional encrypted link.
- Includes a collapsible manual `IP:Port` connection fallback for cross-subnet or broadcast-restricted networks.

### Flexible Pointer, Keyboard & Audio Routing
- **Pointer (Mouse / Trackpad)**: Crosses screen edges seamlessly by default. Choose any device or a specific computer's mouse/trackpad to drive edge-crossing, or optionally lock pointer control to a single screen.
- **Keyboard Follow**: Any connected computer's keyboard automatically types into whichever screen the cursor is currently on, kept in sync across peers via live focus updates (`MFOC`).
- **Low-Latency Audio Convergence**: Streams 48 kHz stereo 10 ms PCM audio over LAN and mixes multiple sources into a single target computer's speakers/headphones, with optional source muting to prevent echo.
- **Saved Profiles**: Save pointer, keyboard, and audio combinations as named profiles and switch live without disconnecting.

### Leader Key Sequences & Custom Commands
- Configure any **Leader key** (defaults to `Ctrl + Alt + L` on Windows / Linux and `⌘ + ⌥ + L` on macOS, customizable via the built-in key recorder) and timeout.
- Bind arbitrary multi-key Leader sequences (e.g. `Leader m r`, `Leader a l`, `Leader a t`) or direct global hotkeys to routing actions, saved profiles, or screen layouts.
- Reorder and pin custom commands to control their exact order in the command palette, with a live **Which-Key HUD** showing available follow-up keys during Leader mode.
- **`Ctrl + Alt + F12`** / **`⌘ + ⌥ + F12`** always reclaims full local control immediately.

### Saved Screen Positions & Live Command Palette Preview
- Arrange screens by dragging in the **Layout** tab and save common relative positions (e.g., remote on the right, left, or below).
- Switching layouts syncs across connected peers live (`MLAY`) without disconnecting.
- Selecting any saved layout in the command palette displays a live split-pane topology preview before switching with **`Enter`**.

## Shortcuts

All shortcut hints in the UI automatically adapt to your operating system (`Ctrl`/`Alt` on Windows & Linux, `⌘`/`⌥` on macOS).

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

## Development & Build

Requirements: **Go 1.27+**, **Node.js 22+** (Windows desktop builds use WebView2). If [Just](https://github.com/casey/just) is installed:

```powershell
# Install Go and frontend dependencies
just setup

# Start desktop app in dev mode (MyGo + Vite HMR)
just dev

# Regenerate Go -> TypeScript RPC bindings
just generate

# Build desktop app into bin/desktop-panel/
just build

# Run Go tests, go vet, and frontend build
just check
```

Without `just`:

```powershell
npm --prefix frontend ci
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 generate
npm --prefix frontend run build
go test -race ./...
```

## Platform Support

- **Windows**: Pure Go low-level input hooks (`WH_MOUSE_LL` / `WH_KEYBOARD_LL`), `SendInput`, WASAPI Loopback audio capture, and `waveOut` mixed playback (zero CGO).
- **macOS**: Pure Go (`purego`) CoreGraphics `CGEventTap` / `CGEventPost`, clipboard via `pbpaste`/`pbcopy`, and AudioToolbox `AudioQueue` playback (zero CGO; requires Accessibility / Input Monitoring permissions; Core Audio Process Tap detection included for macOS 14.2+).
- **Linux (X11)**: Pure Go `xgb` / `XTEST` split pointer/keyboard capture and injection with `CLIPBOARD` sync.
- **Legacy CLI (`cmd/deskflow-go`)**: Retained for compatibility with Deskflow / Barrier 1.6–1.8 CLI server/client workflows (`just build-cli`).

## Verification

```sh
go vet ./...
go test -race ./...
npm --prefix frontend run build
```

Tests cover packet encoding/decoding, bounded input queues, multi-source PCM audio mixing and jitter capping, symmetric 6-digit pairing codes, mTLS 1-click approval handshakes, bidirectional split pointer/keyboard routing with live edge-crossing keyboard follow, Leader multi-key sequences, and live layout synchronization.
