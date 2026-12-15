# Optional Mac to Windows LAN audio

Use this source-build option with a paired Mac running a Seam version that lacks system capture. Keep it disabled when the Mac already sends native Seam audio to avoid duplicate playback. The bridge is off by default.

Windows starts the Mac helper over SSH when the pinned peer is connected and selected as an audio source. SSH carries the session key. Audio uses AES-GCM encrypted UDP, 48 kHz stereo Opus and 20 ms packets. The receiver buffers about 200–300 ms and recovers missing frames from delayed copies. Long outages can still interrupt playback. Turning off aggregation or disconnecting stops the helper.

## Mac setup

Use macOS 14.2 or later with Remote Login enabled for your account. From the checkout root, build the sender and capture app. Supply an arm64 libopus dynamic library via LIBOPUS.

~~~sh
set -e
out="$HOME/.local/share/seam-lan"
app="$out/SeamAudio.app"
mkdir -p "$app/Contents/MacOS"
go build -o "$out/seam-lan" ./cmd/lan-audio
go build -o "$app/Contents/MacOS/SeamAudio" ./cmd/lan-capture
cp cmd/lan-capture/Info.plist "$app/Contents/"
cp cmd/lan-audio/capture.sh "$out/"
cp "$LIBOPUS" "$out/libopus.0.dylib"
codesign --force --sign - "$app"
~~~

Grant Seam Audio system audio recording permission when macOS asks. Rebuilding a locally signed app may require a new grant.

## Windows setup

Build Seam from this branch and place an x64 libopus DLL named `opus.dll` beside Seam.exe. Configure Windows OpenSSH for key-based login using the Mac's private IPv4 address as the host. Verify its host key and confirm noninteractive SSH works first.

Set these process environment variables before starting Seam.

| Variable | Value |
| --- | --- |
| SEAM_LAN_LOCAL_IP | Windows LAN IPv4 address |
| SEAM_LAN_MAC_IP | Mac LAN IPv4 address |
| SEAM_LAN_PEER | Paired Mac's exact Seam device name |
| SEAM_LAN_PIN | Paired Mac certificate's lowercase SHA-256 fingerprint without separators |

Use stable private addresses. The two addresses must differ. The bridge uses these addresses directly and does not fall back to another host. Both endpoints need UDP connectivity. Select Windows as the audio destination. Check `%LOCALAPPDATA%\Seam\lan-stats.txt` for packet and recovery counters. Remove the variables and restart Seam to disable the bridge.
