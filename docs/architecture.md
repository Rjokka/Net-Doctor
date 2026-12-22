# 架构说明

## 设计原则

- **只读诊断**：不修改系统网络设置，只采集数据并输出建议；所有建议都附带风险等级与可复制命令，由用户自行确认执行。
- **真实数据**：所有指标来自真实测量，失败明确报错或说明降级原因，不用模拟数据占位。
- **可测试**：速率计算、统计、采样计量写成纯函数/可注入结构；网络测试使用 `httptest` 与依赖注入，不依赖外网。
- **跨平台**：OS 相关逻辑隔离在 `internal/sysinfo/`，通过构建标签拆分；外部命令带超时并支持降级。
- **无 CGO**：仅使用纯 Go 依赖（`gopkg.in/yaml.v3`、`golang.org/x/net/icmp`），可交叉编译四平台二进制。
- **默认参数集中**：所有默认值集中在 `internal/config`，CLI 与 Web 共用同一份配置模型。

## 分层与包职责

| 包 | 职责 |
| --- | --- |
| `cmd/net-doctor` | 程序入口，调用 `internal/cli` |
| `internal/cli` | 子命令解析、参数校验、人类可读/JSON 输出、信号取消 |
| `internal/config` | 默认配置、YAML 加载与严格校验、`Duration` 类型 |
| `internal/version` | 版本信息（可由 ldflags 注入） |
| `internal/speed` | 测速引擎：统计、延迟/抖动/丢包、下载、上传、节点选择与回退、结果模型 |
| `internal/sysinfo` | 平台相关系统信息：接口/速率、Wi-Fi、虚拟网卡/TUN、系统 DNS、系统代理、连接数/Top 进程、默认路由与 traceroute |
| `internal/diagnose` | 诊断编排：本机链路、DNS 并发对比、代理/VPN 只读检测、连接数、路由、Bufferbloat、可选公网信息 |
| `internal/server` | 自建测速节点（`/latency`、`/download`、`/upload`、`/healthz`） |
| `internal/infer` | 11 类瓶颈推断规则（纯函数，输入诊断 + 测速结果，输出带证据/置信度/风险建议的结论） |
| `internal/report` | 评分、MAC/公网 IP 脱敏、JSON/Markdown/HTML 导出 |
| `internal/store` | 本地 JSON 历史存储（原子写入）与两次报告对比 |
| `internal/check` | 一键体检编排：诊断 → 测速 → Bufferbloat → 推断 → 报告，统一进度事件 |
| `internal/web` | 本地 Web API、SSE 任务进度/取消、设置、历史/对比/导出、嵌入前端资源 |
| `web/` | Vue 3 + TypeScript + Vite + ECharts 前端（首页/结果/历史/设置），`dist` 通过 `go:embed` 打包 |

## 整体数据流

```text
                      ┌─────────────────────────────┐
                      │        CLI (net-doctor)      │
                      │ check / speed / diagnose /   │
                      │ report / serve / server      │
                      └──────────────┬──────────────┘
                                     │ config + options
              ┌──────────────────────┼───────────────────────┐
              ▼                      ▼                       ▼
     ┌────────────────┐    ┌──────────────────┐    ┌──────────────────┐
     │ internal/web   │───▶│  internal/check  │───▶│ internal/report  │
     │ API + SSE + UI │    │  一键体检编排     │    │ 评分/脱敏/导出    │
     └───────┬────────┘    └────┬────────┬────┘    └────────┬─────────┘
             │                  │        │                  │
             │                  ▼        ▼                  ▼
             │          ┌──────────┐  ┌────────┐   ┌────────────────┐
             │          │diagnose  │  │ speed  │   │ internal/store │
             │          │ 系统诊断  │  │ 测速   │   │ 历史 + 对比     │
             │          └────┬─────┘  └───┬────┘   └────────────────┘
             │               ▼            ▼
             │          ┌────────────────────────┐
             │          │ internal/sysinfo       │
             │          │ 平台相关只读系统信息     │
             │          └────────────────────────┘
             ▼
     ┌────────────────┐
     │ Vue3 + ECharts │  (web/dist 通过 go:embed 嵌入二进制)
     └────────────────┘
```

## 测速引擎（M1）

```text
CLI (flags + config)
        │  Options
        ▼
speed.Runner
  ├─ 构建 HTTP 客户端（可选环境代理）
  ├─ 节点健康检查（失败自动切换备选并记录 fallback）
  ├─ 延迟阶段：网关 / 公共节点 / 自定义目标
  │    ├─ ICMP（可用时）
  │    ├─ TCP（含连接被拒绝的 RTT）
  │    └─ HTTP（TTFB，含建连与 TLS）
  ├─ 下载阶段：多连接 + 单连接对比（meter 按单调时钟分桶）
  ├─ 上传阶段：流式随机数据 POST（meter 同上下载）
  └─ Result（JSON 可序列化）
```

### 采样与计量

- `meter` 以单调时钟记录起点，预热窗口内的字节计入 `warmup_bytes` 并丢弃；稳态窗口内按 `sample_interval` 分桶累计字节。
- 平均速率：`bytes × 8 / elapsed_seconds / 1e6`（Mbps）。
- 峰值：采样桶内最高瞬时速率；最后一个桶按实际覆盖时长折算。
- 取消或提前结束时按实际稳态经过时长计算平均速率，并标记 `cancelled`。

### 节点回退

- 启动时按配置顺序探测节点（HTTP GET 节点延迟 URL），选择首个健康节点。
- 若下载/上传阶段失败，依次尝试后续节点；每次切换记录 `node_fallbacks`（from/to/reason）并追加警告。
- 所有节点均不可达时返回明确错误，不产生占位结果。

## 诊断与推断（M2–M3）

- `diagnose.Run` 顺序执行各诊断项并生成 `checks` 摘要 + 详细结构化结果（`local`、`dns`、`proxy`、`connections`、`route`、`bufferbloat`、`public_info`），单项失败不会中断整体。
- `infer.Evaluate` 是纯函数：输入诊断结果、测速结果与阈值，输出 `Finding` 列表（中文假设、严重程度、置信度、原始证据、指标与带风险等级的建议）。覆盖规则：Wi-Fi 弱信号/低协商速率、有线百兆、DNS 慢/超时、代理/VPN、Bufferbloat、本地链路丢包、运营商方向丢包、单连接 vs 多连接、公网延迟高、连接数异常、测速失败（本地断网/节点不可用）。
- `report.Build` 计算总分与分项得分，生成结论卡片；`report.Mask` 脱敏 MAC 与公网 IP；`report.Render` 支持 JSON / Markdown / 自包含 HTML。
- `store.Store` 以 JSON 文件保存历史（原子写入、损坏文件跳过），`store.Compare` 计算两次报告在分数、速率、延迟与结论增删上的差异。

## 一键体检编排（M3–M4）

`check.Run` 阶段与 SSE 事件对应：

1. `connectivity`：本机接口、网关、Wi-Fi/百兆、连接数、路由
2. `dns`：系统 DNS 与公共 DNS 并发对比
3. `proxy`：环境变量、系统代理、TUN、常见端口/进程（只读）
4. `latency`：延迟/抖动/丢包
5. `download`：多连接 + 单连接对比
6. `upload`：默认跳过，显式开启后执行
7. `bufferbloat`：空闲 vs 下载满载延迟增量
8. `infer`：规则引擎生成结论

每个阶段通过 `Options.Progress` 回调发出 `ProgressEvent`（`stage`、`status`、`message`），CLI 直接渲染，Web 通过 SSE 推送给前端。取消时 `check.Run` 返回已测得的部分报告并标记 `cancelled`。

## Web 任务与 SSE（M4）

- `POST /api/check` 创建后台任务并立即返回 `job id`；任务进度通过 `GET /api/check/{id}/events` 以 `text/event-stream` 推送（事件 `progress` / `done` / `error`）。
- 事件带内存缓冲，客户端重连时回放；`POST /api/check/{id}/cancel` 取消任务并保留部分结果。
- 报告原始数据保存在本地历史；API 与导出默认按设置脱敏，`show_sensitive=1` 或设置页开关可显示原始信息。
- 设置页修改的节点、上传开关、敏感信息开关保存在本地 `web-settings.json`，仅影响 NetDoctor 自身行为。
- 前端构建产物 `web/dist` 通过 `web/embed.go` 的 `go:embed all:dist` 嵌入二进制；服务端对非 `/api` 的无扩展名路径回退到 `index.html` 以支持 History 路由。

## 构建与发布（M5）

- `.github/workflows/ci.yml`：
  - `lint`：`gofmt` 检查 + `go vet ./...`
  - `frontend`：Node 22，`npm ci && npm run build`
  - `test`：Ubuntu / Windows / macOS 三平台 `go vet`、`go test ./...`、`go build ./...`；Linux 额外 `go test -race ./...`
  - `build`：`CGO_ENABLED=0` 交叉编译 `windows/amd64`、`darwin/arm64`、`darwin/amd64`、`linux/amd64` 并上传 artifact
- `.github/workflows/release.yml`：推送 `v*` tag 时触发；构建前端、交叉编译四平台二进制、生成 `SHA256SUMS`，通过 `gh release create` 创建 Release 并附加全部资产。
- 版本号通过 `-ldflags -X github.com/Rjokka/Net-Doctor/internal/version.*` 注入。

## 扩展指引

- 新增诊断项：在 `internal/sysinfo` 或 `internal/diagnose` 实现，带超时与降级；在 `diagnose.Run` 中登记 `CheckResult`。
- 新增推断规则：在 `internal/infer` 添加纯函数规则与单测，设置 `rule_id` 并在前端 `ruleLabels` 中补充中文名。
- 新增前端页面：在 `web/src/views` 添加视图与路由，修改后运行 `cd web && npm run build` 并提交 `web/dist`。
