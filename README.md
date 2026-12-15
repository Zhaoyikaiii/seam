# deskflow-go

Deskflow 键鼠共享核心的 Go 实现。服务端采集本机输入，客户端在自己的桌面注入事件。鼠标移到屏幕边缘即可切换。按 **Ctrl+Alt+F12** 可以立即返回服务端。客户端断线时会释放已注入的按键和鼠标按钮。

## 桌面界面

MyGo 和 React 提供深色托盘命令面板。首次启动时显示面板，之后可以从系统托盘或用 **Ctrl+Alt+Space** 唤起。隐藏面板后，共享仍在后台运行。通过托盘菜单或搜索 **退出 Deskflow Go** 可停止共享并退出。

| 快捷键 | 操作 |
| --- | --- |
| Ctrl+Alt+Space | 唤起或隐藏面板。主机正在控制远程屏幕时，会先收回本机键鼠。 |
| ↑ / ↓ 和 Enter | 选择并执行搜索结果 |
| Ctrl+K | 返回命令搜索 |
| Ctrl+Enter | 启动共享、连接主机或停止当前连接 |
| Ctrl+1 / Ctrl+2 / Ctrl+3 | 打开屏幕布局、连接设置或活动日志 |
| Ctrl+S | 保存设置或布局 |
| Esc | 清除搜索、返回命令面板或隐藏面板 |

在 **屏幕布局** 中可以拖动、添加和重命名远程屏幕。启动共享前保存布局，运行时可以看到哪些设备在线，以及键鼠当前由哪个屏幕接收。

1. 在主机选择 **共享本机键鼠**，把另一台电脑的屏幕名称加入布局。
2. 在另一台电脑选择 **由其他电脑控制**，填写主机地址及布局中的屏幕名称。
3. 打开两台电脑的 **连接设置**，交换页面中显示的证书指纹。把远程电脑的指纹填到主机的受信任列表，把主机的指纹填到远程电脑的主机指纹字段。
4. 在主机点击 **启动共享**，再在另一台电脑点击 **连接主机**。

Windows 桌面版使用 WebView2。使用 Go 1.27.3 或更新版本和 Node.js 22.12 或更新版本构建。

安装了 Just 时，可以在项目根目录运行 `just setup` 和 `just build`。运行 `just` 可查看全部任务。

```powershell
npm --prefix frontend ci
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 generate
go run github.com/egoist/mygo/cmd/mygo@v0.11.1 build -skip-installer
```

构建结果位于 `bin/desktop-panel/windows-amd64/`。应用在本机用户配置目录下保存布局和设备证书。运行时可通过 `-profile <目录>` 使用独立配置。

## 构建

命令行入口使用同一 Go 模块。Windows 和 Linux X11 的构建都不需要 CGO。Linux 运行时需要支持 XTEST 的 Xorg 会话。

```powershell
go build -trimpath -o deskflow-go.exe ./cmd/deskflow-go
```

```sh
CGO_ENABLED=0 go build -trimpath -o deskflow-go ./cmd/deskflow-go
```

## 两台电脑运行

每台电脑各生成一对证书和私钥，并交换命令输出的 SHA-256 指纹。私钥保存在生成它的电脑上。

```powershell
# 主机
.\deskflow-go.exe cert -name main -cert main.pem -key main.key

# 客户端
.\deskflow-go.exe cert -name laptop -cert laptop.pem -key laptop.key
```

主机使用仓库中的 [layout.example.json](layout.example.json)。它把 `laptop` 放在 `main` 右侧。可以添加相邻的网格单元来配置更多电脑。

```powershell
# 主机。将 CLIENT_SHA256 替换为客户端证书指纹。
.\deskflow-go.exe server -layout layout.example.json -cert main.pem -key main.key -trust-client CLIENT_SHA256 -clipboard

# 客户端。将 SERVER_IP 和 SERVER_SHA256 替换为主机地址及其证书指纹。
.\deskflow-go.exe client -server SERVER_IP:24800 -name laptop -cert laptop.pem -key laptop.key -trust-server SERVER_SHA256 -clipboard
```

Linux 使用 `./deskflow-go` 运行同样的参数。服务端默认监听 TCP 24800，可以用 `-listen` 指定监听地址。客户端默认自动重连，`-once` 可在断开后退出。正常退出使用 **Ctrl+C**。

两端加 `-clipboard` 可共享 UTF-8 纯文本，单次文本大小上限为 64 KiB。Windows 通过 Win32 API 读写剪贴板。X11 通过 `CLIPBOARD` selection 与桌面应用交换文本。

## 协议与覆盖范围

- 实现 Deskflow 1.6–1.8 的基础握手、心跳、键鼠事件和纯文本剪贴板。服务端默认使用 `Barrier` 握手标识，也支持 `-protocol Synergy`。
- TLS 默认启用。服务端可用 `-trust-client` 接受多个以逗号分隔的指纹。原版客户端无法出示受信任的证书时，可显式使用 `-allow-unverified-clients`。双方都关闭 TLS 的调试环境可以使用 `-plain`。
- 键鼠核心覆盖 Windows 和 Linux X11。macOS、Wayland、服务模式、键盘布局同步、文件拖放和富文本剪贴板尚未移植。启动时读取桌面尺寸，更改显示器布局后需重启共享。
- 协议参考的上游源码。 [Deskflow 42cb8af](https://github.com/deskflow/deskflow/tree/42cb8af242ef9f0b4b64e58a9fba1fd8f07fc7be)

## 性能与验证

连接复用接收缓冲区。服务端用有界队列合并连续的绝对鼠标移动，并保留按键和按钮的顺序。单次网络写入最多批处理 32 个输入事件。队列无法继续容纳离散输入时会结束该连接，让客户端释放已按下的键。

```sh
go test -race ./...
go test -run '^$' -bench . -benchmem ./internal/protocol ./internal/share
```

基准覆盖单条鼠标消息的编解码和入队，均可做到每次 0 堆分配。基准耗时只衡量对应的 Go 函数，端到端延迟还取决于系统输入、网络和物理设备。

在两个隔离的 X11 桌面之间验证了切屏、鼠标移动、按键、点击、滚轮和双向中文剪贴板。在 Windows 上验证了官方 Deskflow 1.27.0 客户端连接 Go 服务端，以及 Go 客户端使用 TLS 1.3 连接官方服务端。在 X11 上另外验证了 Go 客户端与 Barrier 2.4 服务端协商协议 1.6。
