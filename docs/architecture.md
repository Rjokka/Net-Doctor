# 架构说明（M1）

## 设计原则

- **只读诊断**：不修改系统网络设置，只采集数据并输出建议。
- **真实数据**：所有指标来自真实测量，失败明确报错。
- **可测试**：速率计算、统计、采样计量写成纯函数/可注入结构；网络测试使用 `httptest` 与依赖注入，不依赖外网。
- **跨平台**：OS 相关逻辑隔离在 `internal/sysinfo/`，通过构建标签拆分；外部命令带超时并支持降级。
- **无 CGO**：仅使用纯 Go 依赖（`gopkg.in/yaml.v3`、`golang.org/x/net/icmp`）。

## 包职责

| 包 | 职责 |
| --- | --- |
| `cmd/net-doctor` | 程序入口，调用 `internal/cli` |
| `internal/cli` | 子命令解析、参数校验、人类可读/JSON 输出、信号取消 |
| `internal/config` | 默认配置、YAML 加载与校验、`Duration` 类型 |
| `internal/speed` | 测速引擎：统计、延迟/抖动/丢包、下载、上传、节点选择与回退、结果模型 |
| `internal/sysinfo` | 平台相关系统信息；M1 提供默认网关探测 |
| `internal/version` | 版本信息（可由 ldflags 注入） |

## 测速数据流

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

## 采样与计量

- `meter` 以单调时钟记录起点，预热窗口内的字节计入 `warmup_bytes` 并丢弃；稳态窗口内按 `sample_interval` 分桶累计字节。
- 平均速率：`bytes × 8 / elapsed_seconds / 1e6`（Mbps）。
- 峰值：采样桶内最高瞬时速率；最后一个桶按实际覆盖时长折算。
- 取消或提前结束时按实际稳态经过时长计算平均速率，并标记 `cancelled`。

## 节点回退

- 启动时按配置顺序探测节点（HTTP GET 节点延迟 URL），选择首个健康节点。
- 若下载/上传阶段失败，依次尝试后续节点；每次切换记录 `node_fallbacks`（from/to/reason）并追加警告。
- 所有节点均不可达时返回明确错误，不产生占位结果。

## M2–M4 扩展

| 包 | 职责 |
| --- | --- |
| `internal/diagnose` | 本机连接/Wi-Fi/100M/虚拟网卡、DNS 并发对比、代理/VPN 只读检测、连接数、路由/traceroute、Bufferbloat、可选公网信息 |
| `internal/server` | 自建测速节点（`/latency`、`/download`、`/upload`、`/healthz`） |
| `internal/infer` | 11 类瓶颈推断规则（纯函数，输入诊断 + 测速结果，输出带证据/置信度/风险建议的结论） |
| `internal/report` | 评分、MAC/公网 IP 脱敏、JSON/Markdown/HTML 导出 |
| `internal/store` | 本地 JSON 历史存储（原子写入）与两次报告对比 |
| `internal/check` | 一键体检编排：诊断 → 测速 → Bufferbloat → 推断 → 报告，统一进度事件 |
| `internal/web` | 本地 Web API、SSE 任务进度/取消、设置、历史/对比/导出、嵌入前端资源 |
| `web/` | Vue 3 + TypeScript + Vite + ECharts 前端（首页/结果/历史/设置），`dist` 通过 `go:embed` 打包 |

### Web 任务与 SSE

- `POST /api/check` 创建后台任务并立即返回 `job id`；任务进度通过 `GET /api/check/{id}/events` 以 `text/event-stream` 推送（事件 `progress` / `done` / `error`）。
- `POST /api/check/{id}/cancel` 取消任务；`check.Run` 返回已测得的部分报告并标记 `cancelled`。
- 报告原始数据保存在本地历史（默认 `~/.config/net-doctor/history`）；API 与导出默认按设置脱敏，`show_sensitive=1` 或设置页开关可显示原始信息。
- 设置页修改的节点、上传开关、敏感信息开关保存在本地 `web-settings.json`，仅影响 NetDoctor 自身行为。

## 后续里程碑

- M5：GitHub Actions 完善、发布流程、文档完善与 v0.1.0 tag。
