# NetDoctor

跨平台网络诊断工具（CLI + 本地 Web 界面），用于**真实测速**、定位网络瓶颈并给出可执行的改进建议。

> **只诊断、不自动修复**：NetDoctor 是只读诊断工具，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。所有建议都需要你自行确认后手动执行，并附带风险等级与可复制命令。
>
> **不造假数据**：所有数值均为真实测量结果；测速失败会明确报错并说明原因，不会用模拟数据占位。

## 当前进度

已完成 **M1–M4**（脚手架与测速引擎、诊断与自建测速节点、推断/报告/历史、本地 Web 界面）；M5（发布/tag）尚未进行。

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| M1 | 脚手架、YAML 配置、延迟/抖动/丢包/下载/上传引擎、`net-doctor speed`、单测 | ✅ 已完成 |
| M2 | sysinfo、DNS、代理、连接数、路由、Bufferbloat、自建测速节点 `server`、`diagnose` | ✅ 已完成 |
| M3 | 瓶颈推断引擎、报告（JSON/MD/HTML）、历史存储与对比、`check` / `report` | ✅ 已完成 |
| M4 | 本地 Web 服务、Vue 3 + TS + Vite + ECharts 前端、SSE 进度、`serve` | ✅ 已完成 |
| M5 | GitHub Actions 完善、文档完善、v0.1.0 发布/tag | ⏳ 计划中 |

## 环境要求

- Go 1.22 及以上（不依赖 CGO，可交叉编译）
- Windows / macOS / Linux

## 构建与运行

```bash
# 构建前端（产物在 web/dist，会通过 go:embed 打进 Go 二进制）
cd web && npm install && npm run build && cd ..

# 构建 CLI（无 CGO）
go build -o bin/net-doctor ./cmd/net-doctor

# 查看版本
./bin/net-doctor version

# 一键体检（诊断 + 测速 + Bufferbloat + 推断 + 评分，默认保存历史）
./bin/net-doctor check
./bin/net-doctor check --download --upload --duration 10s --connections 4
./bin/net-doctor check --json

# 仅诊断（本机连接、DNS、代理/VPN、连接数、路由、Bufferbloat）
./bin/net-doctor diagnose
./bin/net-doctor diagnose --json
./bin/net-doctor diagnose --public-info   # 可选：查询公网出口 IP/ASN（默认关闭）

# 仅测速：延迟/抖动/丢包 + 下载（默认 4 并行连接 + 1 单连接对比）
./bin/net-doctor speed

# 测速：显式开启上传（上传默认关闭）
./bin/net-doctor speed --download --upload --duration 10s --connections 4

# 导出报告（默认导出最新历史；默认脱敏 MAC/公网 IP）
./bin/net-doctor report --format html -o report.html
./bin/net-doctor report --format json --id <报告ID>
./bin/net-doctor report --format md --show-sensitive

# 启动本地 Web 界面（默认 http://127.0.0.1:7788）
./bin/net-doctor serve
./bin/net-doctor serve --port 7788 --no-open

# 启动自建测速节点（默认端口 7789）
./bin/net-doctor server --port 7789
```

全局参数：`--json`、`--no-color`、`--timeout`、`--config`。

### 本地 Web 界面（`net-doctor serve`）

- **首页**：显著提示“只诊断、不修改系统网络设置”；「一键体检」按钮；8 个阶段（连通性 → DNS → 代理 → 延迟/丢包 → 下载 → 上传 → Bufferbloat → 推断）SSE 实时进度与取消；支持无网络/节点超时/权限不足/取消等状态提示。
- **结果页**：总分环、分项得分、网速仪表、ECharts 速率曲线、延迟/抖动/丢包卡片、结论列表（按严重程度排序，可展开证据与建议、复制命令）、导出 JSON/Markdown/HTML。
- **历史页**：本地历史记录、选择两条对比（分数/速率/延迟/新增与已解决结论）、查看与删除。
- **设置页**：测试节点（增删改、主备顺序）、默认是否测上传、是否显示敏感信息（MAC/公网 IP）；设置仅保存在本机。

### 自建测速节点（`net-doctor server`）

启动后提供：`GET /latency`、`GET /download?bytes=N`、`POST /upload`、`GET /healthz`。
在配置 `speed.nodes` 或 Web 设置页中添加该节点即可做局域网/自托管精确测试（默认单次下载上限 100 MiB、上传上限 256 MiB）。

### 诊断与推断说明

- **诊断项**：本机接口/速率/Wi-Fi 信号与协商速率/虚拟网卡/TUN、网关 RTT、系统 DNS 与公共 DNS 并发解析对比（慢/失败/不一致）、代理/VPN 只读检测（环境变量、系统代理、TUN、常见端口/进程）、TCP 连接数与 Top 进程（权限不足降级）、默认路由与简化 traceroute（命令不可用时说明）、Bufferbloat（空闲 vs 下载满载延迟增量）、可选公网信息（默认关闭）。
- **推断规则（11 类）**：Wi-Fi 弱信号/低协商速率、有线 100M 瓶颈、DNS 慢/超时、代理/VPN、Bufferbloat、本地链路丢包、运营商方向丢包、单连接 vs 多连接、公网延迟高、连接数异常、测速失败区分“本地没网/节点不可用”。每条结论包含中文推断、严重程度、置信度、原始证据与带风险等级的可执行建议（不自动执行）。
- **报告与历史**：总分（0–100）+ 分项得分 + 结论卡片；本地 JSON 历史存储（默认 `~/.config/net-doctor/history`，可用 `store.dir` 修改）；两次结果可对比；MAC 与公网 IP 默认脱敏，`--show-sensitive` 或设置页可手动显示。

### `speed` 参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `--download` | `true` | 是否执行下载测速（`--download=false` 可关闭） |
| `--upload` | `false` | 是否执行上传测速；上传默认关闭，需显式开启（配置 `speed.upload_enabled: true` 也会开启） |
| `--duration` | `10s` | 稳态测量时长（预热 1s 丢弃） |
| `--connections` | `4` | 下载/上传并行连接数（单连接对比始终为 1） |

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

`nodes` 列表按顺序作为主节点与备选节点；不配置时使用内置节点。`{bytes}` 会在下载时替换为 `chunk_size`。

## 隐私与合规

- 默认无遥测、无云端上传；测速结果只输出到终端或你指定的位置。
- 仅对公共测速端点或你明确配置/授权的节点测速；不提供绕过限速、破解或攻击能力。
- 详细说明见 [docs/privacy.md](docs/privacy.md)。

## 已知局限

- ICMP 需要系统权限或允许非特权 ping socket；不可用时自动降级为 TCP/HTTP 探测，并在结果中注明。
- HTTP 延迟探测包含建连与 TLS 开销，比 ICMP RTT 偏大；网关 TCP 探测在网关不响应任何探测端口时会报告丢包并说明原因。
- 峰值是采样间隔（默认 250ms）内的最高瞬时速率，受采样间隔影响。
- 经代理测速时结果反映代理链路，不代表本机直连带宽。
- 上传吞吐按传输层从请求体读取的字节计数，服务器端写入完成可能有微小偏差；上传峰值与曲线可能因内核/代理发送缓冲区出现突发，平均速率更能反映持续上传能力。
- DNS 对比直接向公共 DNS 发送 UDP 53 查询；若网络屏蔽 53 端口会显示失败并如实说明（不伪造结果）；系统 DNS 与公共 DNS 返回不同 IP 可能由 CDN/地理调度引起，仅作参考。
- 简化 traceroute 依赖系统 `traceroute`/`tracert` 命令，未安装或权限不足时标记为跳过并说明；ICMP 被屏蔽时可能全部显示超时，不能据此判断线路故障。
- Wi-Fi/连接数/Top 进程等平台信息受系统权限与命令可用性影响（Windows 使用 PowerShell/netsh，macOS 使用 networksetup/scutil/lsof），不可用时会降级并说明。
- Bufferbloat 依赖可用的延迟与下载测速节点；未测速、节点不可达或取消时会标记为跳过/未完成。
- 评分是基于分项指标与结论惩罚的启发式分数，用于快速比较，不等同于运营商 SLA 测速。
- 前端构建产物 `web/dist` 已提交以便直接 `go build`；修改前端后需重新 `cd web && npm run build`。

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
├── docs/                  # 架构、隐私等文档
├── .github/workflows/     # CI
├── README.md LICENSE CONTRIBUTING.md SECURITY.md CHANGELOG.md
```

## 参与贡献

见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。

## 许可证

[MIT](LICENSE)
