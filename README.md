# Deskflow Go

面向多电脑协同办公的跨平台外设路由与共享工具（Go + React + MyGo），采用 **Raycast 风格统一命令面板**，支持 **指针、键盘与系统声音的灵活协同**、**局域网自动发现一键配对**、**Leader Key 多键快捷指令**、**常用屏幕相对位置预览切换**以及 **中英文（i18n）实时切换**。

---

## 核心特性

### 1. Raycast 风格统一悬浮面板
- 所有视图（命令面板、路由与配置、快捷键、屏幕布局、附近设备、活动日志）统一在单个 **`780 × 520`** 无边框暗色窗口内无缝切换，无窗口跳动。
- 按 **`Ctrl + Alt + Space`** 全局唤起/隐藏，设置页内支持 **`Tab` / `Shift + Tab`** 循环切换标签。
- 内置 **中 / 英（`中文 / English`）** 实时切换：可点击搜索条或底栏 `EN / 中` 按钮，或在命令面板直接搜索 `English` / `语言` 一键切换。

### 2. 局域网自动发现 + 一键发起与接受
- 启动后后台自动开启 mTLS 监听与局域网 UDP 发现（组播 + 子网广播双通道），无需区分“主机/客户端”、无需手动抄 IP 与 64 位指纹。
- 在一端点击 **`发起连接`**（或在命令面板直接回车邀请附近设备），对端自动弹出确认条与双端一致的 **6 位安全验证码**，点击 **`接受并互联`** 即可完成证书指纹固定、自动加入屏幕布局并建立双向加密通道。
- 同时保留折叠的「手动输入 IP 地址连接」，适配跨网段或禁用广播的网络环境。

### 3. 跨设备指针、键盘与声音灵活协同
- **指针（鼠标 / 触摸板）**：默认沿屏幕边缘自由跨屏；支持选择任意设备指针或指定某台电脑（如 Mac 触摸板）主导跨屏，也可按需锁定单机。
- **键盘自动跟随**：默认 **任意一台已连接电脑的键盘都可跨屏输入**，光标在哪个屏幕就自动向哪台电脑打字（通过实时焦点同步帧 `MFOC` 双向同步）。
- **低延迟音频汇聚**：局域网 48kHz 立体声 10ms PCM 推流与多源混音，支持将多台电脑的系统声音汇聚到同一台电脑扬声器/耳机播放，并支持防回声静音选项。
- **配置方案（Profiles）**：支持将指针/键盘/声音组合保存为多套配置，随时一键或快捷键热切换，无需断开重连。

### 4. Leader Key 组合键序与自定义快捷指令
- 支持录制任意 **Leader 前导键**（默认 `Ctrl + Alt + L`，可自定义如 `Alt + Space`、`Ctrl + ;`、`F8` 等）与等待超时。
- 支持类似 Neovim / tmux 的 **多键序列**（如 `Leader m r` 切远程指针、`Leader a l` 声音汇聚本机、`Leader a t` 开关音频）以及全局直接快捷键。
- 在「快捷键」页可增删编辑任意指令、自由调整顺序与置顶状态（直接决定命令面板展示顺序）；进入 Leader 等待态时底部自动弹出 **Which-Key 提示条**。
- 始终保留 **`Ctrl + Alt + F12`** 紧急收回所有控制权回本机。

### 5. 常用屏幕相对位置 + 命令面板实时预览
- 在「屏幕布局」页拖拽调整多台电脑的相对位置（如 Mac 在右侧 / 左侧 / 下方），可一键 **`存为常用位置`**。
- 切换位置方案时通过 `MLAY` 实时同步到已连接对端，无需断开重连。
- 在命令面板选中任意位置方案时，右侧自动展开 **实时分栏拓扑预览图**，按 `Enter` 立即生效。

---

## 快捷键速查

| 快捷键 | 操作 |
| --- | --- |
| `Ctrl + Alt + Space` | 全局唤起 / 隐藏命令面板 |
| `Ctrl + Alt + L`（可自定义） | 触发 **Leader 前导键**，随后输入自定义键序（如 `m r`、`a l`、`a t`） |
| `Ctrl + Alt + F12` | 紧急收回全部键鼠控制权回本机 |
| `↑` / `↓` 与 `Enter` | 在命令面板选择、预览并执行命令 |
| `Tab` / `Shift + Tab` | 在设置页内顺向 / 反向切换标签（输入框内可用 `Ctrl + Tab`） |
| `Ctrl + 1` ~ `Ctrl + 5` | 快速跳转到 路由与配置 / 快捷键 / 屏幕布局 / 附近设备 / 日志 |
| `Ctrl + K` | 返回命令面板搜索 |
| `Ctrl + S` | 保存布局与配置更改 |
| `Esc` | 清除搜索、返回命令面板或隐藏面板 |

---

## 快速开发与构建

环境要求：**Go 1.27+**、**Node.js 22+**（Windows 桌面版使用 WebView2；安装了 [Just](https://github.com/casey/just) 时可直接用 `just` 任务）。

```powershell
# 安装 Go 与前端依赖
just setup

# 启动桌面应用开发模式（MyGo + Vite 热更新）
just dev

# 重新生成 Go -> TypeScript RPC 绑定
just generate

# 构建桌面应用（输出至 bin/desktop-panel/）
just build

# 运行测试、静态检查与前端构建
just check
```

不使用 `just` 时可直接执行：

```powershell
npm --prefix frontend ci
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 generate
npm --prefix frontend run build
go test -race ./...
```

---

## 平台与协议覆盖

- **桌面端双向互联引擎**（`internal/matrix`、`internal/discovery`、`internal/audio`）：
  - **Windows**：纯 Go 低级钩子（`WH_MOUSE_LL` / `WH_KEYBOARD_LL`）+ `SendInput` + WASAPI Loopback 采集 / `waveOut` 混音播放，零 CGO。
  - **macOS**：纯 Go（`purego`）CoreGraphics `CGEventTap` / `CGEventPost` + `pbpaste/pbcopy` + AudioToolbox `AudioQueue` 播放，零 CGO（需在「隐私与安全性 → 辅助功能 / 输入监控」授权；macOS 14.2+ 系统声音采集已预留 Core Audio Process Tap 探测）。
  - **Linux X11**：纯 Go `xgb` / `XTEST` 键鼠拆分拦截与注入 + `CLIPBOARD` 同步。
- **传统 CLI 兼容模式**（`cmd/deskflow-go`）：保留与上游 Deskflow / Barrier 1.6–1.8 协议兼容的命令行服务端与客户端（`just build-cli`）。

---

## 测试与验证

```sh
go vet ./...
go test -race ./...
npm --prefix frontend run build
```

测试覆盖协议编解码、有界输入队列、音频多源混音与抖动控制、UDP 发现验证码、mTLS 一键发起/接受握手、双向键鼠拆分 + 键盘自动跟随焦点同步、Leader 多键序列以及布局方案实时同步。
