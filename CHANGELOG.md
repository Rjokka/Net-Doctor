# 更新日志

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 风格，版本号遵循语义化版本。

## [Unreleased]

### Added（M1）

- 项目脚手架：Go 1.22 模块、MIT 许可证、README、贡献/安全/更新日志文档、基础 CI。
- YAML 配置系统：内置默认值、文件覆盖、严格字段校验、自定义时长解析。
- 跨平台默认网关探测（Linux `/proc/net/route`、macOS `route`、Windows `route print`，带超时与降级）。
- 测速引擎：
  - 延迟/抖动/丢包：多目标（网关、公共节点、自定义）、ICMP 优先并自动降级 TCP/HTTP、min/avg/p95、抖动、丢包率与探测方式说明。
  - 下载：多连接 + 单连接对比、预热 1s 丢弃、稳态测量、单调时钟、平均/峰值/曲线采样点。
  - 上传：流式 POST 随机数据（不落盘、不整块入内存）、预热 + 稳态、默认关闭。
  - 节点健康检查与自动回退，失败原因如实记录。
- CLI：`net-doctor speed`、`net-doctor version`，全局 `--json`、`--no-color`、`--timeout`、`--config`，支持 Ctrl-C 取消。
- 单元测试与 `httptest` 集成测试，覆盖统计计算、采样计量、延迟探测、下载/上传、节点回退与 CLI 输出。

### Fixed（M1 代码审查修复）

- 修正 `.gitignore` 忽略规则（仅忽略仓库根目录二进制），提交 `cmd/net-doctor/main.go` 入口；CI 增加显式入口构建步骤。
- 根命令带全局参数请求帮助（如 `net-doctor --json --help`）正确返回 0 并将帮助输出到 stdout。
- 下载/上传阶段超时且无数据时返回明确的超时错误，不再误报为空响应/未接收数据。
- 仅配置 `upload_url` 的节点改用 TCP 建连健康检查；缺少 `latency_url` 时复用 `download_url` 推导公共节点延迟目标。
- HTTP 延迟探测不再阻塞读取响应体，避免响应体停滞时把探测拖到超时。
