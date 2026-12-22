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

## 后续里程碑

- M2：扩展 `sysinfo`，新增 DNS/代理/连接数/路由/Bufferbloat 与自建测速服务端。
- M3：推断规则引擎、报告导出、历史存储。
- M4：本地 Web 服务、Vue 3 前端、SSE 进度。
- M5：CI 矩阵、发布流程与完整文档。
