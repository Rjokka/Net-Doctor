# 更新日志

本项目遵循 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/) 风格，版本号遵循语义化版本。

## [Unreleased]

### Changed

- Web 前端视觉改版：采用暖纸底色 + 深松绿/陶土橙的克制配色、小圆角与细线分隔的编辑部风格；所有文字（标题、正文、标签、按钮、表格与卡片内容）居中；首页体检前可直接用分段选择决定是否测上传；空状态与错误提示补充引导；窄屏下阶段列表、表格与节点表单自适应布局。功能与配置项保持不变，并更新 README 真实截图。
- 增加克制的交互动效：路由切换采用 out-in 淡入 + 轻微位移（180–220ms ease-out，不堆叠）；首屏、结果卡片、历史行与对比面板有序淡入；阶段状态、结论展开/收起、按钮与复制反馈平滑过渡；全部基于 transform/opacity，支持 `prefers-reduced-motion`。

## [0.1.0] - 2026-12-23

首个正式版本，包含 M1–M5 全部功能：测速引擎、系统诊断、瓶颈推断、报告与历史、本地 Web 界面、CI 与跨平台发布。

### Added（M5）

- CI 工作流完善：`lint`（gofmt + go vet）、`frontend`（npm ci + npm run build）、`test`（Ubuntu/Windows/macOS 三平台 `go vet` / `go test` / `go build`，Linux 额外执行 `go test -race`）、`build`（windows/amd64、darwin/arm64、darwin/amd64、linux/amd64 无 CGO 构建并上传产物）。
- 新增 Release 工作流：推送 `v*` tag 自动构建前端与四平台二进制，生成 `SHA256SUMS` 并创建 GitHub Release 附加全部资产。
- 文档完善：README 增加真实 Web 首页/结果页截图、安装、快速开始、命令说明、FAQ、隐私说明与“只诊断、不自动修复”免责声明；新增 `docs/api.md`、`docs/platforms.md`；更新 `docs/architecture.md`、`docs/privacy.md`。
- 新增真实脱敏示例报告 `docs/examples/sample-report.md` 与已知局限说明。
- 版本号更新为 `0.1.0`。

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

### Added（M2）

- 扩展 `internal/sysinfo`：网卡类型/速率、Wi-Fi 信号与协商速率、虚拟网卡/TUN、系统 DNS、系统代理（环境变量 + 平台设置，凭据脱敏）、TCP 连接数与 Top 进程（权限不足降级）、简化 traceroute（命令不可用时降级说明）。
- 新增 `internal/diagnose`：本机连接与网关 RTT、Wi-Fi/100M/虚拟网卡检查、系统 DNS 与公共 DNS 并发对比（慢/失败/不一致）、代理/VPN 只读检测（环境变量、系统代理、TUN、常见端口与进程）、TCP 连接数、路由/Traceroute、Bufferbloat（空闲 vs 下载满载延迟增量）、可选公网信息（默认关闭）。
- 新增 `internal/server` 与 `net-doctor server --port 7789`：自建延迟/下载/上传测速节点。
- 新增 `net-doctor diagnose` 命令与配置项（`diagnose.*`、`server.*`、`web.*`、`check.*`）。

### Added（M3）

- 新增 `internal/infer` 规则引擎：覆盖 Wi-Fi 弱信号/低协商速率、有线 100M 瓶颈、DNS 慢/超时、代理/VPN、Bufferbloat、本地链路丢包、运营商方向丢包、单连接 vs 多连接、公网延迟高、连接数异常、测速失败区分本地断网/节点不可用等规则；每条规则含中文推断、严重程度、置信度、原始证据与带风险等级的可执行建议，并有独立单测。
- 新增 `internal/report`：总分（0–100）+ 分项得分、结论卡片、JSON/Markdown/HTML 导出；MAC 与公网 IP 默认脱敏，`--show-sensitive` 可手动显示；HTML 自包含、无外部依赖。
- 新增 `internal/store`：本地 JSON 历史报告存储（原子写入、损坏文件跳过）与两次结果对比（总分/分项/下载/上传/延迟/新增与已解决结论）。
- 新增 `internal/check` 一键体检编排：连通性 → DNS → 代理 → 延迟/丢包 → 下载 → 上传 → Bufferbloat → 推断。
- CLI 新增 `net-doctor check`（默认保存历史）与 `net-doctor report --format json|md|html -o <file>`。

### Added（M4）

- 新增 `internal/web` 本地 Web 服务：设置读写、一键体检任务、SSE 实时进度、取消、历史列表/详情/删除、两次结果对比、JSON/Markdown/HTML 报告下载、嵌入前端静态资源与 SPA 回退。
- 新增 `net-doctor serve --port 7788`（默认仅监听 127.0.0.1，尽力自动打开浏览器，`--no-open` 可关闭）。
- 新增 `web/` 前端（Vue 3 + TypeScript + Vite + ECharts）：
  - 首页：只读提示、一键体检、8 阶段 SSE 进度、取消、实时日志、错误/取消状态；
  - 结果页：总分环、分项得分、ECharts 网速仪表与速率曲线、延迟/抖动/丢包卡片、可展开结论与可复制命令、报告导出；
  - 历史页：本地历史列表、选择两次对比（分数/速率/延迟/结论增删）、查看/删除；
  - 设置页：测试节点增删改、默认上传测速开关、敏感信息显示开关；
  - 构建产物 `web/dist` 通过 `go:embed` 嵌入 Go 二进制。
- CI 增加前端 `npm ci && npm run build` 步骤。

### Fixed（M1 代码审查修复）

- 修正 `.gitignore` 忽略规则（仅忽略仓库根目录二进制），提交 `cmd/net-doctor/main.go` 入口；CI 增加显式入口构建步骤。
- 根命令带全局参数请求帮助（如 `net-doctor --json --help`）正确返回 0 并将帮助输出到 stdout。
- 下载/上传阶段超时且无数据时返回明确的超时错误，不再误报为空响应/未接收数据。
- 仅配置 `upload_url` 的节点改用 TCP 建连健康检查；缺少 `latency_url` 时复用 `download_url` 推导公共节点延迟目标。
- HTTP 延迟探测不再阻塞读取响应体，避免响应体停滞时把探测拖到超时。


