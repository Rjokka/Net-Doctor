# NetDoctor

跨平台网络诊断工具（CLI + 本地 Web 界面），用于**真实测速**、定位网络瓶颈并给出可执行的改进建议。

> **只诊断、不自动修复**：NetDoctor 是只读诊断工具，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。所有建议都需要你自行确认后手动执行，并附带风险等级与可复制命令。
>
> **不造假数据**：所有数值均为真实测量结果；测速或诊断失败会明确报错并说明原因，不会用模拟数据占位。

![Web 首页](docs/images/web-home.png)

## 功能亮点

- **一键体检**（`check` / Web 首页）：连通性 → DNS → 代理/VPN → 延迟/丢包 → 下载 → 上传 → Bufferbloat → 瓶颈推断，8 阶段实时进度，可随时取消并保留部分结果。
- **真实测速**：多连接 + 单连接对比、预热 1s 后稳态测量、单调时钟采样；上传默认关闭、流式随机数据不落盘。
- **系统诊断**：网卡类型/速率、Wi-Fi 信号与协商速率、虚拟网卡/TUN、系统 DNS 与公共 DNS 并发对比、代理/VPN 只读检测、TCP 连接数与 Top 进程、默认路由与简化 traceroute。
- **瓶颈推断（11 类规则）**：每条结论包含中文推断、严重程度、置信度、原始证据与带风险等级的可执行建议。
- **报告与历史**：总分（0–100）+ 分项得分；JSON / Markdown / 自包含 HTML 导出；本地历史与两次对比；MAC 与公网 IP 默认脱敏。
- **本地 Web 界面**：Vue 3 + TypeScript + Vite + ECharts，嵌入单个二进制，无外部 CDN 依赖，默认仅监听 `127.0.0.1:7788`。
- **自建测速节点**：`net-doctor server` 提供延迟/下载/上传端点，适合局域网/自托管精确测试。
- **跨平台、无 CGO**：Windows / macOS / Linux 预编译二进制，无需安装 Go 或 Node。

## 截图

| Web 首页：只读提示 + 一键体检 + 分阶段进度 | 结果页：总分环、速率曲线、结论卡片 |
| --- | --- |
| ![Web 首页](docs/images/web-home.png) | ![结果页](docs/images/web-result.png) |

> 截图来自真实运行 `net-doctor serve` 与真实体检（示例环境为受限容器：ICMP 与公共 DNS UDP 53 被屏蔽、存在本地代理，因此结果如实显示降级与警告）。完整脱敏示例报告见 [docs/examples/sample-report.md](docs/examples/sample-report.md)。

## 安装

### 方式一：下载预编译二进制（推荐）

从 [Releases](https://github.com/Rjokka/Net-Doctor/releases) 下载对应平台文件，并校验 `SHA256SUMS`：

| 平台 | 文件 |
| --- | --- |
| Linux amd64 | `net-doctor-linux-amd64` |
| macOS Apple Silicon | `net-doctor-darwin-arm64` |
| macOS Intel | `net-doctor-darwin-amd64` |
| Windows amd64 | `net-doctor-windows-amd64.exe` |

```bash
# Linux 示例
chmod +x net-doctor-linux-amd64
mv net-doctor-linux-amd64 /usr/local/bin/net-doctor
net-doctor version
```

### 方式二：从源码构建

环境要求：Go 1.22+（不依赖 CGO）；如需修改前端，另需 Node.js 20+。

```bash
# 前端产物已提交在 web/dist；修改前端后需重新构建
cd web && npm install && npm run build && cd ..

# 构建 CLI（无 CGO）
CGO_ENABLED=0 go build -o bin/net-doctor ./cmd/net-doctor

# 查看版本
./bin/net-doctor version
```

## 快速开始

```bash
# 1. 一键体检（诊断 + 测速 + Bufferbloat + 推断 + 评分，默认保存本地历史）
net-doctor check

# 2. 启动本地 Web 界面（默认 http://127.0.0.1:7788）
net-doctor serve

# 3. 仅诊断（不测速）
net-doctor diagnose

# 4. 仅测速
net-doctor speed

# 5. 导出一份 HTML 报告
net-doctor report --format html -o report.html
```

## 命令说明

全局参数：`--json`、`--no-color`、`--timeout <dur>`、`--config <path>`。

| 命令 | 说明 |
| --- | --- |
| `check` | 一键体检，默认保存历史；支持 `--download`、`--upload`、`--duration`、`--connections`、`--single`、`--public-info`、`--no-save`、`--show-sensitive`、`--json` |
| `speed` | 测速：延迟/抖动/丢包 + 下载（默认 4 并行 + 单连接对比）；上传需 `--upload` 显式开启 |
| `diagnose` | 只读诊断：本机连接、DNS 对比、代理/VPN、连接数、路由/Traceroute、Bufferbloat；`--public-info` 可选 |
| `report` | 导出报告：`--format json\|md\|html`、`-o <path>`、`--id <报告ID>`、`--input <json>`、`--show-sensitive` |
| `serve` | 本地 Web 界面：`--port 7788`、`--host 127.0.0.1`、`--no-open` |
| `server` | 自建测速节点：`--port 7789`、`--host 0.0.0.0` |
| `version` | 显示版本、提交、构建时间与运行环境 |

### 常用示例

```bash
# 一键体检：开启上传，缩短时长与连接数
net-doctor check --upload --duration 10s --connections 4

# 仅诊断（JSON 输出，便于脚本处理）
net-doctor diagnose --json

# 仅测速：延迟/抖动/丢包 + 下载
net-doctor speed

# 测速：开启上传
net-doctor speed --download --upload --duration 10s --connections 4

# 导出最新历史为 HTML（默认脱敏 MAC/公网 IP）
net-doctor report --format html -o report.html
net-doctor report --format json --id <报告ID>
net-doctor report --format md --show-sensitive

# 启动本地 Web（默认 127.0.0.1:7788，自动打开浏览器）
net-doctor serve --port 7788 --no-open

# 启动自建测速节点（默认 0.0.0.0:7789）
net-doctor server --port 7789
```

### `speed` / `check` 测速参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--download` | `true` | 是否执行下载测速（`--download=false` 可关闭） |
| `--upload` | `false` | 是否执行上传测速；上传默认关闭，需显式开启（配置 `speed.upload_enabled: true` 也会开启） |
| `--duration` | `10s` | 稳态测量时长（预热 1s 丢弃） |
| `--connections` | `4` | 下载/上传并行连接数（单连接对比始终为 1） |
| `--single` | `true` | 下载时是否执行单连接对比 |
| `--public-info` | `false` | 是否查询公网出口 IP/ASN（默认关闭） |

## 本地 Web 界面（`net-doctor serve`）

- **首页**：显著提示“只诊断、不修改系统网络设置”；「一键体检」按钮；8 个阶段 SSE 实时进度与取消；支持无网络/节点超时/权限不足/取消等状态提示。
- **结果页**：总分环、分项得分、网速仪表、ECharts 速率曲线、延迟/抖动/丢包卡片、结论列表（按严重程度排序，可展开证据与建议、复制命令）、导出 JSON/Markdown/HTML。
- **历史页**：本地历史记录、选择两条对比（分数/速率/延迟/新增与已解决结论）、查看与删除。
- **设置页**：测试节点增删改、主备顺序、默认是否测上传、是否显示敏感信息（MAC/公网 IP）；设置仅保存在本机。
- 默认仅监听 `127.0.0.1`，无鉴权，请勿直接暴露到公网或不可信局域网。

## 自建测速节点（`net-doctor server`）

启动后提供：`GET /latency`、`GET /download?bytes=N`、`POST /upload`、`GET /healthz`。
在配置 `speed.nodes` 或 Web 设置页中添加该节点即可做局域网/自托管精确测试（默认单次下载上限 100 MiB、上传上限 256 MiB）。

```yaml
speed:
  nodes:
    - name: self-hosted
      latency_url: http://192.168.1.10:7789/latency
      download_url: http://192.168.1.10:7789/download?bytes={bytes}
      upload_url: http://192.168.1.10:7789/upload
```

## 诊断与推断说明

- **诊断项**：本机接口/速率/Wi-Fi 信号与协商速率/虚拟网卡/TUN、网关 RTT、系统 DNS 与公共 DNS 并发解析对比（慢/失败/不一致）、代理/VPN 只读检测（环境变量、系统代理、TUN、常见端口/进程）、TCP 连接数与 Top 进程（权限不足降级）、默认路由与简化 traceroute（命令不可用时说明）、Bufferbloat（空闲 vs 下载满载延迟增量）、可选公网信息（默认关闭）。
- **推断规则（11 类）**：Wi-Fi 弱信号/低协商速率、有线 100M 瓶颈、DNS 慢/超时、代理/VPN、Bufferbloat、本地链路丢包、运营商方向丢包、单连接 vs 多连接、公网延迟高、连接数异常、测速失败区分“本地没网/节点不可用”。每条结论包含中文推断、严重程度、置信度、原始证据与带风险等级的可执行建议（不自动执行）。
- **报告与历史**：总分（0–100）+ 分项得分 + 结论卡片；本地 JSON 历史存储（默认 `~/.config/net-doctor/history`，可用 `store.dir` 修改）；两次结果可对比；MAC 与公网 IP 默认脱敏，`--show-sensitive` 或设置页可手动显示。

## 测速引擎说明

- **延迟 / 抖动 / 丢包**：对网关、公共节点与自定义目标连续探测。优先 ICMP（可用时），否则回退 TCP 或 HTTP；HTTP 探测包含 TCP/TLS 建连与服务器响应，不等同于纯网络层 RTT。输出最小/平均/P95、抖动（相邻成功样本 RTT 差的平均值）与丢包率，并注明每个目标的探测方式与局限。
- **下载**：默认 4 并行连接 + 1 单连接对比；先预热 1s 丢弃，再稳态测量；`Mbps = 字节数 × 8 / 秒 / 1e6`，使用单调时钟；输出平均、峰值（采样间隔内最高瞬时速率）与曲线采样点。
- **上传**：流式 POST 随机数据（分块生成、不落盘、不整块进内存），同样预热 + 稳态；默认关闭。
- **节点与回退**：默认使用 Cloudflare 公共测速端点，备用节点为 OVH 测速文件；节点不可用时会自动切换到备选节点并在结果中告知。所有节点均不可达时明确报错，不输出占位数据。
- **代理环境**：默认遵循 `HTTP_PROXY` / `HTTPS_PROXY` 环境变量；若检测到代理，会在结果中提示流量可能经过代理。可在配置中设置 `speed.use_env_proxy: false` 强制直连。

## 配置文件

默认读取顺序：`--config` 指定路径 → 当前目录 `net-doctor.yaml` → `net-doctor.yml` → `$XDG_CONFIG_HOME/net-doctor/config.yaml`（或 `~/.config/net-doctor/config.yaml`）。未找到配置文件时使用内置默认值。

```yaml
speed:
  duration: 10s
  warmup: 1s
  connections: 4
  single_connection_compare: true
  upload_enabled: false
  use_env_proxy: true
  chunk_size: 25000000          # 单次下载请求字节数
  upload_chunk_size: 8388608    # 单次上传请求字节数
  sample_interval: 250ms
  node_select_timeout: 5s
  latency:
    count: 10
    interval: 200ms
    timeout: 3s
    max_consecutive_failures: 3
    include_gateway: true
    custom_targets:
      - name: 示例自定义目标
        url: tcp://1.1.1.1:443   # 支持 http(s)://、tcp://host:port、icmp://host
  nodes:
    - name: cloudflare
      latency_url: https://speed.cloudflare.com/__down?bytes=0
      download_url: https://speed.cloudflare.com/__down?bytes={bytes}
      upload_url: https://speed.cloudflare.com/__up
    - name: ovh
      latency_url: https://proof.ovh.net/
      download_url: https://proof.ovh.net/files/10Mb.dat
```

`nodes` 列表按顺序作为主节点与备选节点；不配置时使用内置节点。`{bytes}` 会在下载时替换为 `chunk_size`。诊断、服务端、Web 与历史目录相关默认值见 `internal/config` 或 [docs/api.md](docs/api.md)。

## 示例报告与已知局限

- 真实脱敏示例报告：[docs/examples/sample-report.md](docs/examples/sample-report.md)（在受限容器环境中真实运行生成，如实展示 ICMP/公共 DNS 被屏蔽、代理环境与 traceroute 缺失时的降级行为）。
- 已知局限：
  - ICMP 需要系统权限或允许非特权 ping socket；不可用时自动降级为 TCP/HTTP 探测，并在结果中注明。
  - HTTP 延迟探测包含建连与 TLS 开销，比 ICMP RTT 偏大；网关 TCP 探测在网关不响应任何探测端口时会报告丢包并说明原因（容器/受限网络常见）。
  - 峰值是采样间隔（默认 250ms）内的最高瞬时速率，受采样间隔影响。
  - 经代理测速时结果反映代理链路，不代表本机直连带宽。
  - 上传吞吐按传输层从请求体读取的字节计数，服务器端写入完成可能有微小偏差；上传峰值与曲线可能因内核/代理发送缓冲区出现突发，平均速率更能反映持续上传能力。
  - DNS 对比直接向公共 DNS 发送 UDP 53 查询；若网络屏蔽 53 端口会显示失败并如实说明（不伪造结果）；系统 DNS 与公共 DNS 返回不同 IP 可能由 CDN/地理调度引起，仅作参考。
  - 简化 traceroute 依赖系统 `traceroute`/`tracert` 命令，未安装或权限不足时标记为跳过并说明；ICMP 被屏蔽时可能全部显示超时，不能据此判断线路故障。
  - Wi-Fi/连接数/Top 进程等平台信息受系统权限与命令可用性影响（Windows 使用 PowerShell/netsh，macOS 使用 networksetup/scutil/lsof），不可用时会降级并说明。
  - Bufferbloat 依赖可用的延迟与下载测速节点；未测速、节点不可达或取消时会标记为跳过/未完成。
  - 评分是基于分项指标与结论惩罚的启发式分数，用于快速比较，不等同于运营商 SLA 测速。
  - 前端构建产物 `web/dist` 已提交以便直接 `go build`；修改前端后需重新 `cd web && npm run build`。

## 隐私与合规

- 默认无遥测、无云端上传；测速结果只输出到终端或你指定的本地位置。
- 仅对公共测速端点或你明确配置/授权的节点测速；不提供绕过限速、破解或攻击能力。
- 报告中的 MAC 与公网 IP 默认脱敏；历史记录保存在本机用户目录。
- 详细说明见 [docs/privacy.md](docs/privacy.md)。

## FAQ

**Q：NetDoctor 会自动修复网络问题吗？**
不会。它只做只读诊断与建议，所有修改都需要你自行确认并手动执行；建议中会标注风险等级与可复制命令。

**Q：为什么网关显示 100% 丢包，但下载测速正常？**
常见于容器、云主机或企业网络：ICMP 与网关常见 TCP 端口被屏蔽，导致网关探测无响应。报告会注明该情况，请结合下载、延迟与 DNS 指标判断，不要仅凭网关丢包断定故障。

**Q：为什么公共 DNS 对比全部失败？**
可能是网络屏蔽 UDP 53（企业网/容器很常见）。NetDoctor 会如实显示失败原因，不会伪造成功结果；可改用系统 DNS 与其他指标判断。

**Q：上传测速为什么默认关闭？**
上传会消耗上行流量并可能影响当前网络使用，因此默认关闭，需要 `--upload` 或设置页手动开启。

**Q：测速结果受代理影响吗？**
默认遵循 `HTTP_PROXY` / `HTTPS_PROXY`，检测到代理时结果会提示“反映代理链路”；可在配置中设置 `speed.use_env_proxy: false` 强制直连（不改动系统代理）。

**Q：如何做局域网/自托管精确测试？**
在另一台机器运行 `net-doctor server --port 7789`，把节点 URL 加入配置 `speed.nodes` 或 Web 设置页，再运行 `check` / `speed`。

**Q：Web 服务可以暴露到公网吗？**
不建议。默认仅监听 `127.0.0.1` 且无鉴权；如确需局域网访问，请自行评估风险并限制来源。

**Q：报告会上传到哪里？**
不会上传。历史与设置都只保存在本机用户配置目录；导出文件由你自行保存与分享。

**Q：支持哪些平台？**
Windows amd64、macOS arm64/amd64、Linux amd64 提供预编译二进制；其他架构可从源码交叉编译。详见 [docs/platforms.md](docs/platforms.md)。

## 项目结构

```text
net-doctor/
├── cmd/net-doctor/        # CLI 入口
├── internal/
│   ├── check/             # 一键体检编排（诊断 + 测速 + Bufferbloat + 推断 + 报告）
│   ├── cli/               # 命令解析与输出
│   ├── config/            # YAML 配置与默认值
│   ├── diagnose/          # 诊断：本机、DNS、代理、连接数、路由、Bufferbloat
│   ├── infer/             # 瓶颈推断规则引擎（11 类规则）
│   ├── report/            # 评分、脱敏、JSON/Markdown/HTML 导出
│   ├── server/            # 自建测速节点
│   ├── speed/             # 测速引擎（延迟/抖动/丢包/下载/上传/节点回退）
│   ├── store/             # 本地历史报告与对比
│   ├── sysinfo/           # 平台相关系统信息（按 _linux/_darwin/_windows 拆分）
│   ├── version/           # 版本信息（ldflags 可覆盖）
│   └── web/               # 本地 Web API + SSE + 静态资源服务
├── web/                   # Vue3 + TS + Vite + ECharts 前端（dist 通过 go:embed 打包）
├── docs/                  # 架构、API、平台、隐私与示例报告
├── .github/workflows/     # CI 与 Release 工作流
├── README.md LICENSE CONTRIBUTING.md SECURITY.md CHANGELOG.md
```

## 文档

- [架构说明](docs/architecture.md)
- [API 说明](docs/api.md)
- [平台说明](docs/platforms.md)
- [隐私说明](docs/privacy.md)
- [示例报告](docs/examples/sample-report.md)
- [更新日志](CHANGELOG.md)

## 参与贡献

见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。

## 许可证

[MIT](LICENSE)
