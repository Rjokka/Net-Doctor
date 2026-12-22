# NetDoctor

跨平台网络诊断工具（CLI + 本地 Web 界面），用于**真实测速**、定位网络瓶颈并给出可执行的改进建议。

> **只诊断、不自动修复**：NetDoctor 是只读诊断工具，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。所有建议都需要你自行确认后手动执行，并附带风险等级与可复制命令。
>
> **不造假数据**：所有数值均为真实测量结果；测速失败会明确报错并说明原因，不会用模拟数据占位。

## 当前进度

当前为 **M1：脚手架 + 配置 + 速度引擎 + CLI `speed` + 单测**。

| 里程碑 | 内容 | 状态 |
| --- | --- | --- |
| M1 | 脚手架、YAML 配置、延迟/抖动/丢包/下载/上传引擎、`net-doctor speed`、单测 | ✅ 已完成 |
| M2 | sysinfo、DNS、代理、连接数、路由、Bufferbloat、自建测速节点 `server` | ⏳ 计划中 |
| M3 | 瓶颈推断引擎、报告（JSON/MD/HTML）、历史存储 | ⏳ 计划中 |
| M4 | 本地 Web 服务、Vue 3 前端、SSE 进度、导出 | ⏳ 计划中 |
| M5 | GitHub Actions、文档完善、v0.1.0 发布 | ⏳ 计划中 |

## 环境要求

- Go 1.22 及以上（不依赖 CGO，可交叉编译）
- Windows / macOS / Linux

## 构建与运行

```bash
# 构建
go build -o bin/net-doctor ./cmd/net-doctor

# 查看版本
./bin/net-doctor version

# 测速：延迟/抖动/丢包 + 下载（默认 4 并行连接 + 1 单连接对比）
./bin/net-doctor speed

# 测速：显式开启上传（上传默认关闭）
./bin/net-doctor speed --download --upload --duration 10s --connections 4

# 机器可读输出
./bin/net-doctor speed --json

# 指定配置文件 / 整体超时 / 关闭颜色
./bin/net-doctor speed --config ./net-doctor.yaml --timeout 60s --no-color
```

全局参数：`--json`、`--no-color`、`--timeout`、`--config`。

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

## 已知局限（M1）

- ICMP 需要系统权限或允许非特权 ping socket；不可用时自动降级为 TCP/HTTP 探测，并在结果中注明。
- HTTP 延迟探测包含建连与 TLS 开销，比 ICMP RTT 偏大；网关 TCP 探测在网关不响应任何探测端口时会报告丢包并说明原因。
- 峰值是采样间隔（默认 250ms）内的最高瞬时速率，受采样间隔影响。
- 经代理测速时结果反映代理链路，不代表本机直连带宽。
- 上传吞吐按传输层从请求体读取的字节计数，服务器端写入完成可能有微小偏差；上传峰值与曲线可能因内核/代理发送缓冲区出现突发，平均速率更能反映持续上传能力。

## 项目结构

```text
net-doctor/
├── cmd/net-doctor/        # CLI 入口
├── internal/
│   ├── cli/               # 命令解析与输出
│   ├── config/            # YAML 配置与默认值
│   ├── speed/             # 测速引擎（延迟/抖动/丢包/下载/上传/节点回退）
│   ├── sysinfo/           # 平台相关系统信息（按 _linux/_darwin/_windows 拆分）
│   └── version/           # 版本信息（ldflags 可覆盖）
├── docs/                  # 架构、隐私等文档
├── .github/workflows/     # CI
├── README.md LICENSE CONTRIBUTING.md SECURITY.md CHANGELOG.md
```

## 参与贡献

见 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告。

## 许可证

[MIT](LICENSE)
