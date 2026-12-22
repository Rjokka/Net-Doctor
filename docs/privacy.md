# 隐私说明

NetDoctor 是本地优先的只读诊断工具：**无遥测、无云端账号、无云端上传**。

## 数据收集与存储

- **不收集使用数据**：没有埋点、统计、崩溃上报或更新检查。
- **本机处理**：诊断与测速全部在本机完成；结果默认只输出到终端或写入你指定的文件。
- **历史记录**：`net-doctor check` 与 Web 一键体检默认把报告保存在本机用户配置目录：
  - Linux：`~/.config/net-doctor/history`
  - macOS：`~/Library/Application Support/net-doctor/history`
  - Windows：`%AppData%\net-doctor\history`
  - 可用配置 `store.dir` 修改；`--no-save` 可单次不保存；Web 历史页可删除单条记录。
- **Web 设置**：设置页内容保存在 `~/.config/net-doctor/web-settings.json`（权限 `0600`），仅包含测速节点列表、上传开关与敏感信息显示开关。

## 脱敏

- 报告中 **MAC 地址**默认仅保留前三段（如 `00:16:3e:**:**:**`），**公网 IP**默认仅保留前两段。
- 私有/内网 IP（如 `192.168.x.x`、`10.x.x.x`）与网关地址通常不视为敏感信息，但可能暴露内网拓扑，分享前请自行检查。
- 默认脱敏；只有显式使用 `--show-sensitive`、`?show_sensitive=1` 或设置页开启“显示敏感信息”时才显示原始值。
- 历史存储中保存的是原始报告，读取/导出时按需脱敏；如设备共享，请注意本机历史目录权限。

## 网络请求

- **测速与延迟探测**：向配置的测速节点（默认 Cloudflare，备用 OVH）或你自行配置/授权的节点发送 HTTP/HTTPS 请求；延迟探测可能使用 ICMP/TCP/HTTP。任何在线测速都会向对端暴露出口 IP，这是不可避免的。
- **DNS 对比**：向配置的公共 DNS（默认 AliDNS、DNSPod、Cloudflare、Google、Quad9）发送 UDP 53 查询，查询的是配置中的固定测试域名（默认 `baidu.com`、`qq.com`、`taobao.com`、`github.com`、`cloudflare.com`、`google.com`）。
- **代理/VPN 检测**：只读读取环境变量、系统代理配置、TUN/虚拟网卡与常见本地代理端口/进程，不修改任何设置，不上传检测结果。
- **公网信息查询**：`--public-info` / `diagnose.public_info.enabled` 默认关闭；开启后会请求 `https://ipinfo.io/json` 获取出口 IP/ASN，并在报告中脱敏。
- **本地 Web 服务**：默认仅监听 `127.0.0.1:7788`，无鉴权；请勿绑定到 `0.0.0.0` 或公网地址。Web 前端不加载任何外部 CDN 资源。
- **自建测速节点**：`net-doctor server` 仅接收测速请求并丢弃上传数据，不落盘、不记录请求内容；默认监听 `0.0.0.0:7789`，请仅在可信网络使用。

## 只读与安全边界

- NetDoctor **不会**修改 DNS、代理、MTU、路由、注册表、防火墙或任何系统网络设置，也不会自动执行建议中的命令。
- 不读取与诊断无关的个人文件；系统信息读取仅限于网络接口、路由、DNS、代理配置、连接统计与进程名/PID。
- 不提供绕过限速、破解、攻击或未授权测试能力；请仅对你有权测试的网络与节点使用。

## 分享报告前

- 默认报告已脱敏 MAC 与公网 IP，但仍可能包含主机名、内网 IP、代理地址、进程名与测速节点。
- 对外分享前建议通读报告，必要时删除或替换主机名与内网地址。
- 示例报告见 [examples/sample-report.md](examples/sample-report.md)，由真实运行生成并已默认脱敏。
