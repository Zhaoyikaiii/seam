# WinKeys

WinKeys 是 Mac 版 Seam 的快捷键模块，支持 macOS 13 及以上版本。配置窗口和按键处理都运行在 Seam 进程内。Windows 无需另装 WinKeys。

## 在 Seam 中打开

在 Mac 或与它互联的 Windows 上唤出 Seam 命令面板，搜索「WinKeys」，执行「WinKeys · 配置 Windows 快捷键」。配置窗口会在对应的 Mac 上打开。「快捷键」页也有相同入口。关闭设置窗口后，快捷键仍然有效。

默认勾选「随 Seam 启动」。取消勾选不会停止当前会话，需要立即暂停时请关掉右上角的映射开关。独立版和内置版共用偏好设置。升级前请退出旧版 WinKeys。使用临时签名的 Seam 在升级后可能需要重新授权。

## 试用

1. 在「系统设置 → 隐私与安全性 → 辅助功能」中允许 Seam。内置版只使用 Seam 的权限。若列表里没有它，点「＋」添加「应用程序」中的 Seam。窗口会自动检查权限。
2. 默认只处理 Seam 转发的按键。将鼠标移到 Mac 屏幕，或把 Seam 的键盘目标指定为 Mac。新版 Seam 识别到内置 WinKeys 后会自动跳过旧映射。若 Windows 仍用旧测试版，请先关闭其 Windows 快捷键选项。
3. 点击试键框，按 Ctrl+A、Ctrl+C、右方向键、Ctrl+V。原句应出现两次。按住 Alt 连按 Tab，松开 Alt 确认切换应用。按住 Shift 可反向切换。
4. 默认单按 Win 打开聚焦搜索，Win+空格切换输入法，Win+Tab 打开调度中心。单按需在 0.65 秒内松开。要改成台前调度，请在「窗口管理 → 单按 Win」中选择。已保存的选择在升级后仍然有效。

## 快捷键清单

首次使用默认勾选 79 项。逐项勾选后立即生效并保存。「全选」和「全不选」只影响当前分组或搜索结果。「恢复 Windows 默认」勾选所有项目，保留键盘来源、单按 Win 的动作和总开关状态。右上角的总开关可暂停映射，保留个人选择。

| 分组 | 示例和注意事项 |
| --- | --- |
| 常用快捷键 | Ctrl+C / V / X、Ctrl+Shift+V、Ctrl+左键。部分应用自行定义粘贴格式。 |
| 窗口管理 | Win+左右方向键贴靠，Win+↑ 填充可用桌面，Win+↓ 还原 WinKeys 调整前的尺寸，再按最小化。全屏和固定尺寸窗口可能无法调整。 |
| 系统操作 | Win+E 打开个人文件夹，Win+S 打开聚焦，Win+Shift+S 区域截图到剪贴板，Win+V 打开 macOS 26 及以上版本的聚焦剪贴板历史。若 Windows 在转发前拦截了组合键，Mac 无法响应。 |
| 文字编辑 | Home、End、Ctrl+Home、Ctrl+End 和加 Shift 的选择操作可分别设置。 |
| 应用与标签 | Ctrl+T、Ctrl+W、Ctrl+Shift+T 以及 Ctrl+数字等。具体效果取决于应用。 |
| 访达 | 只在识别到访达文件视图时转换 F2、Enter、Delete 和剪切移动。可用临时文件试用。Ctrl+X 后先复制，Ctrl+V 时才移动文件。中间改写剪贴板会取消移动。 |
| 兼容性 | 在识别到的终端中保留 Ctrl+C 中断，Ctrl+Shift+C 复制。默认跳过常用远程桌面和虚拟机应用。 |

「包括本机键盘」会同时转换接在 Mac 上的键盘，此时 Option 对应 Alt，Command 对应 Win。试键区只显示最近识别到的快捷键、来源和次数，退出后清空。访达文件移动只检查剪贴板的更新序号和数据类型，不保存文件路径或输入文本。

## 在 Mac 构建

安装 Xcode 命令行工具后，在仓库根目录执行 `bash cmd/winkeys/embed.sh path/to/Seam.app`，即可把动态库打进已构建的 Seam。以下命令仅用于开发独立版。独立运行时需单独授权 WinKeys。

```sh
bash cmd/winkeys/build.sh
open bin/winkeys/WinKeys.app
```

构建产物位于 `bin/winkeys`。更新临时签名的应用后，macOS 可能要求重新授权辅助功能。
