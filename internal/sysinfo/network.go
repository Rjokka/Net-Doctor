package sysinfo

import (
	"context"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// proxyEnvNames 是只读采集的代理相关环境变量。
var proxyEnvNames = []string{
	"HTTP_PROXY", "http_proxy",
	"HTTPS_PROXY", "https_proxy",
	"ALL_PROXY", "all_proxy",
	"NO_PROXY", "no_proxy",
}

// Collect 采集本机网络概况（接口、网关、DNS、代理）。
func Collect(ctx context.Context) NetworkInfo {
	return NetworkInfo{
		Interfaces: Interfaces(ctx),
		Gateway:    DefaultGateway(ctx),
		DNS:        SystemDNS(ctx),
		Proxy:      SystemProxy(ctx),
	}
}

// SystemProxy 返回环境变量与平台系统代理设置（凭据已脱敏）。
func SystemProxy(ctx context.Context) ProxyInfo {
	info := platformSystemProxy(ctx)
	info.Env = collectEnvProxy()
	return info
}

func collectEnvProxy() []EnvProxy {
	var out []EnvProxy
	for _, name := range proxyEnvNames {
		val := os.Getenv(name)
		if val == "" {
			continue
		}
		out = append(out, EnvProxy{Name: name, Value: sanitizeProxyValue(name, val)})
	}
	return out
}

// sanitizeProxyValue 脱敏代理地址中的用户名/密码；NO_PROXY 列表原样保留。
func sanitizeProxyValue(name, raw string) string {
	if strings.HasPrefix(strings.ToUpper(name), "NO_PROXY") {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = url.UserPassword("***", "***")
	return u.String()
}

// ListeningLocalPorts 只读探测本机回环地址上开放的常见代理端口。
func ListeningLocalPorts(ctx context.Context, ports []int, timeout time.Duration) []int {
	if timeout <= 0 {
		timeout = 150 * time.Millisecond
	}
	var open []int
	for _, port := range ports {
		if ctx.Err() != nil {
			break
		}
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
		d := net.Dialer{Timeout: timeout}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			open = append(open, port)
		}
	}
	return open
}

// proxyProcessNames 是常见代理/VPN 进程名（小写匹配）。
var proxyProcessNames = []string{
	"clash", "clash-meta", "mihomo", "v2ray", "xray", "sing-box", "trojan",
	"shadowsocks", "ss-local", "ss-redir", "ss-server", "privoxy", "squid", "tor",
	"openvpn", "wireguard-go", "wireguard", "tailscaled", "zerotier-one",
	"hysteria", "naive", "v2raya", "gost", "proxifier", "warp-svc", "cloudflared",
}

func filterProxyProcessNames(names []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range names {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" || seen[name] {
			continue
		}
		for _, known := range proxyProcessNames {
			if name == known || strings.HasPrefix(name, known+"-") || strings.HasPrefix(name, known+"_") {
				seen[name] = true
				out = append(out, raw)
				break
			}
		}
	}
	return out
}

// ProxyProcesses 只读列出疑似代理/VPN 进程名（权限不足时返回空切片）。
func ProxyProcesses(ctx context.Context) []string {
	return platformProxyProcesses(ctx)
}

// Interfaces 返回本机网络接口信息。
func Interfaces(ctx context.Context) []InterfaceInfo {
	return platformInterfaces(ctx)
}

// SystemDNS 返回系统 DNS 配置。
func SystemDNS(ctx context.Context) DNSInfo {
	return platformSystemDNS(ctx)
}

// TCPConnections 返回本机 TCP 连接统计与 Top 进程（权限不足时降级）。
func TCPConnections(ctx context.Context, topN int) ConnectionsInfo {
	return platformTCPConnections(ctx, topN)
}

// Traceroute 执行简化 traceroute（命令不可用时返回带 Error 的结果，不报错中断）。
func Traceroute(ctx context.Context, target string, maxHops int, timeout time.Duration) TracerouteResult {
	if maxHops <= 0 {
		maxHops = 15
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	res := platformTraceroute(ctx, target, maxHops, timeout)
	if res.Target == "" {
		res.Target = target
	}
	return res
}

// parseSpeedMbps 解析 "1 Gbps"、"100 Mbps" 等速率字符串。
func parseSpeedMbps(raw string) int {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return 0
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return 0
	}
	val, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		// 尝试提取开头的数字
		end := 0
		for end < len(fields[0]) && ((fields[0][end] >= '0' && fields[0][end] <= '9') || fields[0][end] == '.') {
			end++
		}
		val, err = strconv.ParseFloat(fields[0][:end], 64)
		if err != nil {
			return 0
		}
	}
	unit := ""
	if len(fields) > 1 {
		unit = fields[1]
	}
	switch {
	case strings.HasPrefix(unit, "gbps"), strings.HasPrefix(unit, "gbit"), strings.HasPrefix(unit, "g"):
		return int(val * 1000)
	case strings.HasPrefix(unit, "mbps"), strings.HasPrefix(unit, "mbit"), strings.HasPrefix(unit, "m"):
		return int(val)
	case strings.HasPrefix(unit, "kbps"), strings.HasPrefix(unit, "kbit"), strings.HasPrefix(unit, "k"):
		return int(val / 1000)
	default:
		return int(val)
	}
}
