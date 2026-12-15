set windows-shell := ["cmd.exe", "/d", "/c"]

mygo := "go run github.com/egoist/mygo/cmd/mygo@v0.11.1"

# 查看可用任务
default:
    @just --list --unsorted

# 安装 Go 和 React 依赖
setup:
    go mod download
    npm --prefix frontend ci

# 启动 MyGo 桌面应用和 Vite 开发服务器
dev:
    {{mygo}} dev

# 更新 TypeScript 绑定
generate:
    {{mygo}} generate

# 打包桌面版到 bin/seam/
build:
    {{mygo}} build -skip-installer
    {{if os() == "macos" { "bash cmd/winkeys/embed.sh bin/seam/darwin-arm64/Seam.app" } else { "" }}}

# 将命令行程序构建到 bin/
[env("CGO_ENABLED", "0")]
build-cli:
    go build -trimpath -o bin/ ./cmd/seam-cli

# 运行 Go 测试
test:
    go test ./...

# 运行竞态检测
race:
    go test -race ./...

# 运行测试、Go 静态检查和 React 构建
check: test
    go vet ./...
    npm --prefix frontend run build

# 运行协议和输入队列基准
bench:
    go test -run "^$" -bench . -benchmem ./internal/protocol ./internal/share
