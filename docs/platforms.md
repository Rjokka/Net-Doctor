# 平台说明

NetDoctor 使用纯 Go 实现（无 CGO），支持 Windows、macOS 与 Linux。平台相关逻辑集中在 `internal/sysinfo/`，通过 `_linux.go` / `_darwin.go` / `_windows.go` 构建标签拆分；外部命令全部带超时，不可用或权限不足时降级并在结果中说明原因，不伪造数据。

## 支持矩阵

| 平台 | 架构 | 发布产物 | 说明 |
| --- | --- | --- | --- |
| Linux | amd64 | `net-doctor-linux-amd64` | 主要开发与 CI 环境（含 `go test -race`） |
| macOS | arm64 | `net-doctor-darwin-arm64` | Apple Silicon |
| macOS | amd64 | `net-doctor-darwin-amd64` | Intel |
| Windows | amd64 | `net-doctor-windows-amd64.exe` | PowerShell / netsh / route / tracert |

其他架构（如 linux/arm64）可从源码交叉编译：`CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/net-doctor`。

## 各平台能力与降级

| 能力 | Linux | macOS | Windows | 降级行为 |
| --- | --- | --- | --- | --- |
| 网卡列表/类型/速率 | `/sys/class/net`、ethtool（可选） | `networksetup -listallhardwareports`、`ifconfig` | PowerShell `Get-NetAdapter`、`netsh` | 读取失败时仅显示名称/类型并注明 |
| 默认网关 | `/proc/net/route` | `route -n get default` | `route print` | 无法解析时标记未知，测速仍可进行 |
| Wi-Fi 信号/协商速率 | `iw` / `iwconfig` / `nmcli`（若可用） | `airport -I`、`networksetup`、`system_profiler` | `netsh wlan show interfaces` | 非 Wi-Fi 或命令不可用时跳过并说明 |
| 系统 DNS | `/etc/resolv.conf` | `scutil --dns` | `ipconfig /all`、PowerShell | 失败时尝试解析器探测并注明来源 |
| 系统代理（只读） | 环境变量 + `gsettings`（若可用） | 环境变量 + `scutil --proxy` | 环境变量 + 注册表 `Internet Settings` | 仅读取，不修改；凭据脱敏 |
| TCP 连接数/Top 进程 | `/proc/net/tcp*` + `/proc/*/fd` | `netstat` / `lsof` | `Get-NetTCPConnection` / `netstat -ano` | 权限不足时统计可见部分并标记 `degraded` |
| 简化 Traceroute | 系统 `traceroute`（若安装） | 系统 `traceroute` | 系统 `tracert` | 未安装/失败/超时时跳过并说明；ICMP 被屏蔽时全部超时属正常现象 |
| ICMP 延迟 | 非特权 ICMP（`udp4`/`udp6`）或 `ping` | 同左 | 同左（可能需管理员权限） | 不可用时回退 TCP/HTTP 探测并注明方法 |
| Bufferbloat | 通用 HTTP 实现 | 通用 HTTP 实现 | 通用 HTTP 实现 | 依赖可用延迟/下载节点；失败时标记跳过/错误 |

## 权限说明

- **普通用户即可运行**：测速、DNS 对比、代理只读检测、HTTP/TCP 延迟探测、Web 界面均无需管理员/root。
- **可能受限的项目**：
  - Linux：非特权 ICMP 依赖系统 `ping_group_range`；读取其他用户 socket 归属需要 root；`ethtool` / `iw` 可能受限。
  - macOS：`lsof` 读取其他进程连接可能提示权限不足；`airport` 在新系统中可能不可用。
  - Windows：ICMP 原始套接字、读取全部 TCP 连接、Wi-Fi 详情可能需要管理员权限。
- 受限时 NetDoctor 会明确输出“权限不足/降级”提示，并继续完成其余检查。

## 防火墙与代理环境

- 默认遵循 `HTTP_PROXY` / `HTTPS_PROXY`（可在配置中设 `speed.use_env_proxy: false` 强制直连）。
- 公共 DNS 对比直接发送 UDP 53 查询；若网络屏蔽 53 端口会显示失败并如实说明。
- 某些容器/云主机/企业网络会屏蔽 ICMP 与网关探测端口，导致网关丢包显示 100%。结果会注明“容器或受限网络中常见，不一定是故障”，请结合其他指标判断。

## 安装与运行

- 发布页提供上述四个平台的预编译二进制与 `SHA256SUMS`。
- 不需要安装 Go、Node 或任何运行时；前端资源已通过 `go:embed` 打包进二进制。
- Windows 首次运行若被 SmartScreen 提示，请核对 `SHA256SUMS` 后选择“仍要运行”。

## 构建矩阵（CI）

`.github/workflows/ci.yml` 在每次 push/PR 时执行：

- `lint`：`gofmt` 检查 + `go vet ./...`
- `frontend`：`npm ci && npm run build`
- `test`：Ubuntu / Windows / macOS 三平台 `go vet`、`go test ./...`、`go build ./...`；Linux 额外执行 `go test -race ./...`
- `build`：交叉编译 `windows/amd64`、`darwin/arm64`、`darwin/amd64`、`linux/amd64` 并上传构建产物

`.github/workflows/release.yml` 在推送 `v*` tag 时触发，重新构建前端与四个平台二进制，生成 `SHA256SUMS`，并通过 `gh release create` 创建 GitHub Release 并附加全部资产。
