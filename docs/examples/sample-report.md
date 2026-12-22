# NetDoctor 网络体检报告

- 报告 ID：`20261223-013310-686608`
- 生成时间：2026-12-23 01:33:28 CST
- 工具版本：0.1.0
- 总分：**57 / 100**（D（较差））
- 结论：发现 1 项严重问题，建议优先处理。
- 隐私：已脱敏（MAC 地址与公网 IP 默认隐藏）

## 分项得分

| 项目 | 得分 |
| --- | --- |
| 连通性 | 85 |
| DNS | 32 |
| 延迟/抖动 | 16 |
| 下载 | 85 |
| 上传 | 100 |
| Bufferbloat | 100 |

## 推断结论

### 1. [严重] 丢包集中在网关/第一跳或 Wi-Fi 链路，问题更可能出在本地链路（网线、Wi-Fi 信号、路由器接口）。

- 规则：`packet_loss_local`
- 严重程度：严重
- 置信度：高

**证据**

- 网关丢包：100.0%（0/1 成功）
- 测速网关丢包：100.0%（0/1 成功）

**建议**

1. 检查网线是否松动/破损，尝试更换网线或路由器端口。
2. 如果使用 Wi-Fi：靠近路由器、切换到 5GHz、更换信道，减少干扰。
3. 重启路由器/光猫后复测；仍持续丢包再考虑更换路由器。

风险等级：**低**

可复制命令（请自行确认后执行）：

```bash
ping -c 10 10.48.0.1
net-doctor diagnose --json
```

### 2. [警告] DNS 解析存在慢查询或超时，可能拖慢网页打开与连接建立速度。

- 规则：`dns_slow`
- 严重程度：警告
- 置信度：高

**证据**

- 失败查询数：4
- 慢查询数：4
- 结果不一致域名数：0
- 示例：baidu.com: ，AliDNS 失败，Cloudflare 失败
- 示例：github.com: ，AliDNS 失败，Cloudflare 失败

**建议**

1. 先记录当前 DNS 配置（只读查看），确认是否需要更改。
2. 在系统网络设置或路由器 DHCP 设置中，手动填写低延迟公共 DNS（如 223.5.5.5、119.29.29.29 或 1.1.1.1），只选一个主用和一个备用。
3. 修改后重新运行 net-doctor diagnose，确认系统 DNS 与公共 DNS 均能快速解析。

风险等级：**中**

可复制命令（请自行确认后执行）：

```bash
Windows: ipconfig /all
Linux: cat /etc/resolv.conf
macOS: scutil --dns
验证: nslookup baidu.com
```

### 3. [提示] 检测到代理或 VPN 正在使用，测速与延迟结果可能反映代理链路而非本机直连质量。

- 规则：`proxy_vpn`
- 严重程度：提示
- 置信度：高

**证据**

- 环境变量 HTTP_PROXY：http://127.0.0.1:18080
- 环境变量 http_proxy：http://127.0.0.1:18080
- 环境变量 HTTPS_PROXY：http://127.0.0.1:18080
- 环境变量 https_proxy：http://127.0.0.1:18080

**建议**

1. 分别对比“经代理”和“直连”两种方式的测速结果，判断瓶颈是否在代理/VPN 链路。
2. 如需直连测速，可临时退出代理/VPN 软件，或把配置 speed.use_env_proxy 设为 false（不改动系统代理设置）。
3. 如果必须使用代理，尽量选择距离更近、负载更低的节点。

风险等级：**低**

可复制命令（请自行确认后执行）：

```bash
Linux/macOS 临时直连: env -u HTTP_PROXY -u HTTPS_PROXY -u http_proxy -u https_proxy net-doctor speed
对比结果: net-doctor speed --json
```

### 4. [提示] 单连接下载明显慢于多连接，可能存在单连接限速、高延迟或并发瓶颈（也可能是服务器侧限制）。

- 规则：`single_vs_multi`
- 严重程度：提示
- 置信度：中

**证据**

- 单连接下载：39.84 Mbps
- 多连接下载：95.64 Mbps（2 连接）
- 单/多连接比：41.7%（阈值 50%）

**建议**

1. 更换不同测速节点/服务器复测，排除服务器侧单连接限速。
2. 检查路由器 QoS/流控或运营商是否对单连接限速。
3. 需要大文件下载时，可使用多线程下载工具验证并发收益（注意来源合法）。

风险等级：**低**

可复制命令（请自行确认后执行）：

```bash
net-doctor speed --connections 4 --single
```

## 测速结果

### 延迟 / 抖动 / 丢包

| 目标 | 方式 | 发送 | 接收 | 丢包 | 最小(ms) | 平均(ms) | P95(ms) | 抖动(ms) |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 网关 |  | 1 | 0 | 100.0% | 0.00 | 0.00 | 0.00 | 0.00 |
| 公共节点 (cloudflare) | http | 3 | 3 | 0.0% | 503.18 | 540.61 | 610.87 | 53.84 |

### 下载

- 节点：cloudflare
- 多连接（2）：平均 95.64 Mbps，峰值 211.55 Mbps，数据 34.2 MB
- 单连接（1）：平均 39.84 Mbps，峰值 166.61 Mbps
- 单/多连接比：41.7%

## 诊断明细

| 检查项 | 状态 | 严重程度 | 说明 |
| --- | --- | --- | --- |
| 本机连接与网关 | 警告 | 警告 | 主接口: eth0 (ethernet, 速率 0 Mbps, IP 10.55.154.142)；默认网关: 10.48.0.1；网关探测无响应: 网关无响应（ICMP: 不可用（权限或系统限制）；TCP 端口 [53 80 443 22 445] 均无响应） |
| Wi-Fi 信号与协商速率 | 跳过 | 提示 | 未检测到 Wi-Fi 接口 |
| 有线链路协商速率 | 通过 | 提示 | 检测到有线接口，但无法读取协商速率（权限或驱动限制） |
| 虚拟网卡 / TUN | 通过 | 提示 | 未检测到虚拟网卡或 TUN 接口 |
| TCP 连接数 | 通过 | 提示 | TCP 连接总数: 76；部分进程无权限读取 socket 归属，Top 进程仅统计当前用户可见部分；Top 进程: agent-tool-host(20): 9，browser-ctrl(19): 3，Xvnc(9): 2 |
| 默认路由与 Traceroute | 跳过 | 提示 | 默认网关: 10.48.0.1；traceroute 目标: 1.1.1.1；Traceroute 不可用: traceroute 不可用或执行失败（可能未安装/权限不足）: exec: "traceroute": executable file not found in $PATH；ICMP/路由探测可能被系统或网络屏蔽；这不代表网络故障；traceroute 不可用或执行失败（可能未安装/权限不足）: exec: "traceroute": executable file not found in $PATH |
| DNS 解析对比 | 警告 | 警告 | 系统 DNS 服务器: 10.97.167.7（来源: /etc/resolv.conf）；baidu.com [domestic]: 系统 13ms [110.242.74.102,111.63.65.103,111.63.65.247,124.237.177.164]；AliDNS 失败(1001ms): lookup baidu.com on 10.97.167.7:53: dial udp 223.5.5.5:53: i/o timeout；Cloudflare 失败(1001ms): lookup baidu.com on 10.97.167.7:53: dial udp 1.1.1.1:53: i/o timeout；github.com [foreign]: 系统 203ms [20.247.166.64]；AliDNS 失败(1001ms): lookup github.com on 10.97.167.7:53: dial udp 223.5.5.5:53: i/o timeout；Cloudflare 失败(1001ms): lookup github.com on 10.97.167.7:53: dial udp 1.1.1.1:53: i/o timeout；系统 DNS 与公共 DNS 解析同一批域名；CDN/地理调度可能导致 IP 不同，结果不一致仅供参考；慢阈值 300ms |
| 代理 / VPN 检测 | 警告 | 提示 | 环境变量 HTTP_PROXY=http://127.0.0.1:18080；环境变量 http_proxy=http://127.0.0.1:18080；环境变量 HTTPS_PROXY=http://127.0.0.1:18080；环境变量 https_proxy=http://127.0.0.1:18080；环境变量 NO_PROXY=localhost,127.0.0.1,.svc,.cluster.local,::1；环境变量 no_proxy=localhost,127.0.0.1,.svc,.cluster.local,::1；系统代理未启用（来源: env/gsettings） |
| 公网信息（可选） | 跳过 | 提示 | 默认关闭，以保护隐私（可在配置 diagnose.public_info.enabled 中手动开启） |
| Bufferbloat（空闲 vs 满载延迟） | 跳过 | 提示 | 探测不足：空闲成功 3/3，满载成功 0/2；探测不足：空闲成功 3/3，满载成功 0/2 |

## 警告与失败

- 警告：检测到环境变量 HTTPS_PROXY，测速流量将经过代理，结果反映代理链路而非本机直连带宽；可在配置中设置 speed.use_env_proxy: false 强制直连

## 环境

- 系统：linux/amd64
- 主机名：team-11-h2z2w

---

> 声明：NetDoctor 只做只读诊断，不会自动修改任何系统网络设置（DNS、代理、MTU、路由、注册表、防火墙等）。所有建议与命令需自行确认后手动执行。
