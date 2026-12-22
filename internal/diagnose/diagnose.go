package diagnose

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

// Run 执行完整诊断（本机连接、连接数、路由、DNS、代理、可选 Bufferbloat 与公网信息）。
func Run(ctx context.Context, opts Options) *Result {
	opts = opts.withDefaults()
	start := time.Now()
	res := &Result{
		StartedAt: start,
		Checks:    []CheckResult{},
		Warnings:  []string{},
	}

	opts.emit("connectivity", "start", "检查本机连接与链路 ...")
	netInfo := opts.Provider.Collect(ctx)
	local, localChecks := runLocal(ctx, opts, netInfo)
	res.Local = &local
	res.Checks = append(res.Checks, localChecks...)

	conns, connCheck := runConnections(ctx, opts)
	res.Connections = &conns
	res.Checks = append(res.Checks, connCheck)

	route, routeCheck := runRoute(ctx, opts, netInfo)
	res.Route = &route
	res.Checks = append(res.Checks, routeCheck)
	opts.emit("connectivity", "done", summarizeLocal(local))

	opts.emit("dns", "start", "对比系统 DNS 与公共 DNS 解析 ...")
	dnsRes, dnsCheck := runDNS(ctx, opts, netInfo)
	res.DNS = &dnsRes
	res.Checks = append(res.Checks, dnsCheck)
	opts.emit("dns", "done", summarizeDNS(dnsRes))

	opts.emit("proxy", "start", "只读检测代理与 VPN ...")
	proxy, proxyCheck := runProxy(ctx, opts, netInfo)
	res.Proxy = &proxy
	res.Checks = append(res.Checks, proxyCheck)
	opts.emit("proxy", "done", summarizeProxy(proxy))

	if opts.IncludeBufferbloat {
		opts.emit("bufferbloat", "start", "测量空闲与下载满载延迟增量 ...")
		bb, bbCheck := runBufferbloat(ctx, opts)
		res.Bufferbloat = &bb
		res.Checks = append(res.Checks, bbCheck)
		opts.emit("bufferbloat", "done", summarizeBufferbloat(bb))
	}

	publicInfo, publicCheck := runPublicInfo(ctx, opts)
	res.PublicInfo = &publicInfo
	res.Checks = append(res.Checks, publicCheck)

	res.FinishedAt = time.Now()
	res.DurationMs = res.FinishedAt.Sub(start).Milliseconds()
	return res
}

func runLocal(ctx context.Context, opts Options, netInfo sysinfo.NetworkInfo) (LocalResult, []CheckResult) {
	t0 := time.Now()
	out := LocalResult{
		Interfaces: netInfo.Interfaces,
		Gateway:    netInfo.Gateway,
		Note:       "仅读取本机接口与网关信息，不修改任何网络设置",
	}
	var checks []CheckResult

	// 选择主接口：优先有 IPv4 的物理以太网/Wi-Fi，其次任意有 IPv4 的非回环接口
	for i := range out.Interfaces {
		iface := &out.Interfaces[i]
		if !iface.Up || len(iface.IPv4) == 0 || iface.Type == "loopback" {
			continue
		}
		if iface.Type == "ethernet" || iface.Type == "wifi" {
			out.PrimaryInterface = iface
			break
		}
		if out.PrimaryInterface == nil {
			out.PrimaryInterface = iface
		}
	}
	for i := range out.Interfaces {
		iface := out.Interfaces[i]
		if iface.Type == "wifi" && iface.Wireless != nil && out.WiFi == nil {
			copy := *iface.Wireless
			out.WiFi = &copy
		}
		if iface.IsTUN {
			out.TUNInterfaces = append(out.TUNInterfaces, iface.Name)
		}
		if iface.IsVirtual {
			out.VirtualInterfaces = append(out.VirtualInterfaces, iface.Name)
		}
		if iface.Type == "ethernet" && iface.SpeedMbps > 0 && iface.SpeedMbps <= opts.Wired.SlowLinkMbps {
			out.Wired100M = true
		}
	}

	if netInfo.Gateway != "" {
		target := opts.Provider.ProbeGateway(ctx, 3*time.Second, 3)
		out.GatewayRTT = &GatewayRTT{
			Address:  netInfo.Gateway,
			Method:   string(target.Method),
			Sent:     target.Sent,
			Received: target.Received,
			LossPct:  target.LossPct,
			MinMs:    target.MinMs,
			AvgMs:    target.AvgMs,
			P95Ms:    target.P95Ms,
			JitterMs: target.JitterMs,
			Error:    target.Error,
			Note:     target.Note,
		}
	}

	// 本机连接检查
	evidence := []string{}
	metrics := map[string]any{
		"interface_count": len(out.Interfaces),
		"wired_100m":      out.Wired100M,
	}
	status, severity := "ok", "info"
	var errMsg string
	if out.PrimaryInterface == nil {
		status, severity = "fail", "critical"
		errMsg = "未检测到可用网络接口（没有已启用且带 IPv4 地址的接口）"
		evidence = append(evidence, errMsg)
	} else {
		evidence = append(evidence, fmt.Sprintf("主接口: %s (%s, 速率 %d Mbps, IP %s)",
			out.PrimaryInterface.Name, out.PrimaryInterface.Type, out.PrimaryInterface.SpeedMbps, strings.Join(out.PrimaryInterface.IPv4, ", ")))
	}
	if out.Gateway != "" {
		evidence = append(evidence, fmt.Sprintf("默认网关: %s", out.Gateway))
		metrics["gateway"] = out.Gateway
	} else {
		evidence = append(evidence, "未能识别默认网关")
	}
	if out.GatewayRTT != nil {
		metrics["gateway_avg_ms"] = out.GatewayRTT.AvgMs
		metrics["gateway_loss_pct"] = out.GatewayRTT.LossPct
		if out.GatewayRTT.Received > 0 {
			evidence = append(evidence, fmt.Sprintf("网关延迟: 平均 %.2f ms（%s，丢包 %.1f%%）",
				out.GatewayRTT.AvgMs, out.GatewayRTT.Method, out.GatewayRTT.LossPct))
		} else {
			evidence = append(evidence, "网关探测无响应: "+out.GatewayRTT.Error)
			if status == "ok" {
				status, severity = "warn", "warn"
			}
		}
	}
	if len(out.TUNInterfaces) > 0 {
		evidence = append(evidence, "检测到 TUN/VPN 接口: "+strings.Join(out.TUNInterfaces, ", "))
		metrics["tun_interfaces"] = out.TUNInterfaces
	}
	metrics["virtual_interfaces"] = out.VirtualInterfaces
	checks = append(checks, CheckResult{
		ID:         "local_link",
		Title:      "本机连接与网关",
		Status:     status,
		Severity:   severity,
		Evidence:   evidence,
		Metrics:    metrics,
		Error:      errMsg,
		DurationMs: time.Since(t0).Milliseconds(),
	})

	// Wi-Fi 检查
	checks = append(checks, wifiCheck(out, opts, t0))

	// 有线 100M 检查
	wiredStatus, wiredSeverity := "skip", "info"
	wiredEvidence := []string{"未检测到有线以太网接口"}
	wiredMetrics := map[string]any{"wired_100m": out.Wired100M, "slow_link_mbps": opts.Wired.SlowLinkMbps}
	var wiredErr string
	hasEthernet := false
	for _, iface := range out.Interfaces {
		if iface.Type != "ethernet" || !iface.Up {
			continue
		}
		hasEthernet = true
		if iface.SpeedMbps > 0 {
			wiredMetrics["link_speed_mbps"] = iface.SpeedMbps
			wiredEvidence = []string{fmt.Sprintf("有线接口 %s 协商速率 %d Mbps", iface.Name, iface.SpeedMbps)}
			if iface.SpeedMbps <= opts.Wired.SlowLinkMbps {
				wiredStatus, wiredSeverity = "warn", "warn"
				wiredEvidence = append(wiredEvidence, fmt.Sprintf("协商速率不超过 %d Mbps，可能存在百兆瓶颈", opts.Wired.SlowLinkMbps))
			} else {
				wiredStatus, wiredSeverity = "ok", "info"
			}
			break
		}
	}
	if hasEthernet && wiredStatus == "skip" {
		wiredStatus = "ok"
		wiredEvidence = []string{"检测到有线接口，但无法读取协商速率（权限或驱动限制）"}
	}
	checks = append(checks, CheckResult{
		ID:         "wired_100m",
		Title:      "有线链路协商速率",
		Status:     wiredStatus,
		Severity:   wiredSeverity,
		Evidence:   wiredEvidence,
		Metrics:    wiredMetrics,
		Error:      wiredErr,
		DurationMs: time.Since(t0).Milliseconds(),
	})

	// 虚拟网卡 / TUN 检查
	vStatus, vSeverity := "ok", "info"
	vEvidence := []string{"未检测到虚拟网卡或 TUN 接口"}
	if len(out.VirtualInterfaces) > 0 || len(out.TUNInterfaces) > 0 {
		vStatus, vSeverity = "warn", "info"
		vEvidence = []string{fmt.Sprintf("虚拟网卡: %v；TUN/VPN 接口: %v", out.VirtualInterfaces, out.TUNInterfaces)}
	}
	checks = append(checks, CheckResult{
		ID:         "virtual_interfaces",
		Title:      "虚拟网卡 / TUN",
		Status:     vStatus,
		Severity:   vSeverity,
		Evidence:   vEvidence,
		Metrics:    map[string]any{"virtual_interfaces": out.VirtualInterfaces, "tun_interfaces": out.TUNInterfaces},
		DurationMs: time.Since(t0).Milliseconds(),
	})

	return out, checks
}

func wifiCheck(out LocalResult, opts Options, t0 time.Time) CheckResult {
	check := CheckResult{
		ID:         "wifi",
		Title:      "Wi-Fi 信号与协商速率",
		Status:     "skip",
		Severity:   "info",
		Evidence:   []string{"未检测到 Wi-Fi 接口"},
		Metrics:    map[string]any{},
		DurationMs: time.Since(t0).Milliseconds(),
	}
	if out.WiFi == nil {
		return check
	}
	w := out.WiFi
	check.Metrics = map[string]any{
		"signal_dbm":      w.SignalDBm,
		"signal_pct":      w.SignalPct,
		"link_speed_mbps": w.LinkSpeedMbps,
		"frequency_mhz":   w.FrequencyMHz,
		"band":            w.Band,
		"standard":        w.Standard,
		"ssid":            w.SSID,
	}
	check.Evidence = []string{
		fmt.Sprintf("Wi-Fi: SSID=%s，信号 %d dBm（%d%%），协商速率 %d Mbps，频段 %s，标准 %s",
			w.SSID, w.SignalDBm, w.SignalPct, w.LinkSpeedMbps, w.Band, w.Standard),
	}
	switch {
	case w.SignalDBm <= opts.WiFi.WeakSignalDBm:
		check.Status, check.Severity = "fail", "warn"
		check.Evidence = append(check.Evidence, fmt.Sprintf("信号弱于 %d dBm", opts.WiFi.WeakSignalDBm))
	case w.SignalDBm <= opts.WiFi.FairSignalDBm:
		check.Status, check.Severity = "warn", "warn"
		check.Evidence = append(check.Evidence, fmt.Sprintf("信号一般（阈值 %d dBm）", opts.WiFi.FairSignalDBm))
	default:
		check.Status, check.Severity = "ok", "info"
	}
	return check
}

func runConnections(ctx context.Context, opts Options) (ConnectionsResult, CheckResult) {
	t0 := time.Now()
	info := opts.Provider.TCPConnections(ctx, opts.Connections.TopN)
	out := ConnectionsResult{
		ConnectionsInfo:   info,
		WarnThreshold:     opts.Connections.WarnThreshold,
		CriticalThreshold: opts.Connections.CriticalThreshold,
	}
	check := CheckResult{
		ID:         "connections",
		Title:      "TCP 连接数",
		Status:     "ok",
		Severity:   "info",
		Evidence:   []string{fmt.Sprintf("TCP 连接总数: %d", info.Total)},
		Metrics:    map[string]any{"total": info.Total, "states": info.States, "degraded": info.Degraded, "warn_threshold": out.WarnThreshold, "critical_threshold": out.CriticalThreshold},
		DurationMs: time.Since(t0).Milliseconds(),
	}
	if info.Degraded && info.Note != "" {
		check.Evidence = append(check.Evidence, info.Note)
	}
	if len(info.Top) > 0 {
		var parts []string
		for _, p := range info.Top {
			parts = append(parts, fmt.Sprintf("%s(%d): %d", p.Name, p.PID, p.Count))
		}
		check.Evidence = append(check.Evidence, "Top 进程: "+strings.Join(parts, "，"))
		check.Metrics["top_processes"] = info.Top
	}
	switch {
	case info.Total >= out.CriticalThreshold:
		check.Status, check.Severity = "fail", "warn"
		check.Evidence = append(check.Evidence, fmt.Sprintf("连接数超过严重阈值 %d", out.CriticalThreshold))
	case info.Total >= out.WarnThreshold:
		check.Status, check.Severity = "warn", "warn"
		check.Evidence = append(check.Evidence, fmt.Sprintf("连接数超过警告阈值 %d", out.WarnThreshold))
	}
	return out, check
}

func runProxy(ctx context.Context, opts Options, netInfo sysinfo.NetworkInfo) (ProxyDetection, CheckResult) {
	t0 := time.Now()
	p := netInfo.Proxy
	out := ProxyDetection{
		Env:           p.Env,
		SystemEnabled: p.SystemEnabled,
		HTTPProxy:     p.HTTPProxy,
		HTTPSProxy:    p.HTTPSProxy,
		NoProxy:       p.NoProxy,
		AutoConfigURL: p.AutoConfigURL,
		Source:        p.Source,
		Note:          "仅只读检测，不会修改系统代理或 VPN 设置",
	}
	for _, iface := range netInfo.Interfaces {
		if iface.IsTUN {
			out.TUNInterfaces = append(out.TUNInterfaces, iface.Name)
		}
	}
	out.ListeningPorts = opts.Provider.ListeningPorts(ctx, opts.Proxy.CommonPorts, opts.Proxy.PortProbeTimeout)
	if opts.Proxy.DetectProcesses {
		out.Processes = opts.Provider.ProxyProcesses(ctx)
	}
	hasEnv := false
	for _, e := range p.Env {
		if !strings.HasPrefix(strings.ToUpper(e.Name), "NO_PROXY") && e.Value != "" {
			hasEnv = true
			break
		}
	}
	out.Detected = hasEnv || p.SystemEnabled || len(out.TUNInterfaces) > 0 || len(out.ListeningPorts) > 0 || len(out.Processes) > 0

	var evidence []string
	for _, e := range p.Env {
		evidence = append(evidence, fmt.Sprintf("环境变量 %s=%s", e.Name, e.Value))
	}
	if p.SystemEnabled {
		evidence = append(evidence, fmt.Sprintf("系统代理已启用: HTTP=%s HTTPS=%s PAC=%s（来源: %s）", p.HTTPProxy, p.HTTPSProxy, p.AutoConfigURL, p.Source))
	} else if p.Source != "" {
		evidence = append(evidence, "系统代理未启用（来源: "+p.Source+"）")
	}
	if len(out.TUNInterfaces) > 0 {
		evidence = append(evidence, "TUN/VPN 接口: "+strings.Join(out.TUNInterfaces, ", "))
	}
	if len(out.ListeningPorts) > 0 {
		evidence = append(evidence, fmt.Sprintf("本机常见代理端口开放: %v", out.ListeningPorts))
	}
	if len(out.Processes) > 0 {
		evidence = append(evidence, "疑似代理/VPN 进程: "+strings.Join(out.Processes, ", "))
	}
	if len(evidence) == 0 {
		evidence = []string{"未检测到代理环境变量、系统代理、TUN 接口或常见代理端口/进程"}
	}
	status, severity := "ok", "info"
	if out.Detected {
		status, severity = "warn", "info"
	}
	return out, CheckResult{
		ID:         "proxy",
		Title:      "代理 / VPN 检测",
		Status:     status,
		Severity:   severity,
		Evidence:   evidence,
		Metrics:    map[string]any{"detected": out.Detected, "system_enabled": out.SystemEnabled, "env_count": len(p.Env), "tun_count": len(out.TUNInterfaces), "listening_ports": out.ListeningPorts, "processes": out.Processes},
		DurationMs: time.Since(t0).Milliseconds(),
	}
}

func runRoute(ctx context.Context, opts Options, netInfo sysinfo.NetworkInfo) (RouteResult, CheckResult) {
	t0 := time.Now()
	tr := opts.Provider.Traceroute(ctx, opts.Route.Target, opts.Route.MaxHops, opts.Route.Timeout)
	out := RouteResult{
		Gateway:    netInfo.Gateway,
		Traceroute: tr,
		Hops:       len(tr.Hops),
		Note:       tr.Note,
	}
	check := CheckResult{
		ID:         "route",
		Title:      "默认路由与 Traceroute",
		Status:     "ok",
		Severity:   "info",
		Evidence:   []string{fmt.Sprintf("默认网关: %s；traceroute 目标: %s", netInfo.Gateway, opts.Route.Target)},
		Metrics:    map[string]any{"gateway": netInfo.Gateway, "target": opts.Route.Target, "hops": out.Hops},
		DurationMs: time.Since(t0).Milliseconds(),
	}
	if tr.Error != "" {
		check.Status = "skip"
		check.Error = tr.Error
		check.Evidence = append(check.Evidence, "Traceroute 不可用: "+tr.Error)
		check.Evidence = append(check.Evidence, "ICMP/路由探测可能被系统或网络屏蔽；这不代表网络故障")
		out.ICMPBlocked = true
		out.Note = tr.Note
		return out, check
	}
	highLatencyThreshold := opts.Route.HopLatencyWarn.Seconds() * 1000
	for i := range tr.Hops {
		hop := tr.Hops[i]
		if hop.Timeout {
			out.TimeoutHops++
			if out.FirstTimeoutHop == nil {
				copy := hop
				out.FirstTimeoutHop = &copy
			}
			continue
		}
		if len(hop.RTTMs) > 0 {
			var sum float64
			for _, v := range hop.RTTMs {
				sum += v
			}
			avg := sum / float64(len(hop.RTTMs))
			if avg > highLatencyThreshold && out.FirstHighLatencyHop == nil {
				copy := hop
				out.FirstHighLatencyHop = &copy
			}
		}
	}
	if out.Hops > 0 && out.TimeoutHops == out.Hops {
		out.ICMPBlocked = true
		out.Note = "所有跳均为超时，可能 ICMP/UDP 探测被屏蔽，不能据此判断线路故障"
	}
	if len(tr.Hops) > 0 {
		parts := make([]string, 0, len(tr.Hops))
		for _, hop := range tr.Hops {
			if hop.Timeout {
				parts = append(parts, fmt.Sprintf("%d: *", hop.Hop))
				continue
			}
			avg := 0.0
			if len(hop.RTTMs) > 0 {
				for _, v := range hop.RTTMs {
					avg += v
				}
				avg /= float64(len(hop.RTTMs))
			}
			parts = append(parts, fmt.Sprintf("%d: %s %.1fms", hop.Hop, hop.Address, avg))
		}
		check.Evidence = append(check.Evidence, "路径: "+strings.Join(parts, " → "))
	}
	check.Metrics["timeout_hops"] = out.TimeoutHops
	check.Metrics["icmp_blocked"] = out.ICMPBlocked
	if out.ICMPBlocked {
		check.Status, check.Severity = "warn", "info"
		check.Evidence = append(check.Evidence, out.Note)
	} else if out.FirstHighLatencyHop != nil {
		check.Status, check.Severity = "warn", "warn"
		check.Metrics["first_high_latency_hop"] = out.FirstHighLatencyHop.Hop
		check.Evidence = append(check.Evidence, fmt.Sprintf("第 %d 跳延迟超过 %.0f ms", out.FirstHighLatencyHop.Hop, highLatencyThreshold))
	} else if out.FirstTimeoutHop != nil {
		check.Status, check.Severity = "warn", "warn"
		check.Metrics["first_timeout_hop"] = out.FirstTimeoutHop.Hop
		check.Evidence = append(check.Evidence, fmt.Sprintf("第 %d 跳超时（可能屏蔽 ICMP 或存在丢包）", out.FirstTimeoutHop.Hop))
	}
	if out.FirstHighLatencyHop != nil {
		copy := *out.FirstHighLatencyHop
		out.FirstHighLatencyHop = &copy
	}
	if out.FirstTimeoutHop != nil {
		copy := *out.FirstTimeoutHop
		out.FirstTimeoutHop = &copy
	}
	return out, check
}

func runPublicInfo(ctx context.Context, opts Options) (PublicInfoResult, CheckResult) {
	t0 := time.Now()
	out := PublicInfoResult{Enabled: opts.PublicInfo.Enabled}
	check := CheckResult{
		ID:         "public_info",
		Title:      "公网信息（可选）",
		Status:     "skip",
		Severity:   "info",
		Evidence:   []string{"默认关闭，以保护隐私（可在配置 diagnose.public_info.enabled 中手动开启）"},
		Metrics:    map[string]any{"enabled": opts.PublicInfo.Enabled},
		DurationMs: time.Since(t0).Milliseconds(),
	}
	if !opts.PublicInfo.Enabled {
		return out, check
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, opts.PublicInfo.URL, nil)
	if err != nil {
		out.Error = err.Error()
		check.Status, check.Severity, check.Error = "warn", "warn", err.Error()
		return out, check
	}
	req.Header.Set("User-Agent", "NetDoctor")
	resp, err := client.Do(req)
	if err != nil {
		out.Error = err.Error()
		check.Status, check.Severity, check.Error = "warn", "warn", err.Error()
		check.Evidence = []string{"查询公网信息失败: " + err.Error()}
		return out, check
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		out.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		check.Status, check.Severity, check.Error = "warn", "warn", out.Error
		return out, check
	}
	var parsed struct {
		IP      string `json:"ip"`
		Org     string `json:"org"`
		Country string `json:"country"`
		City    string `json:"city"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		out.Error = "解析公网信息失败: " + err.Error()
		check.Status, check.Severity, check.Error = "warn", "warn", out.Error
		return out, check
	}
	out.IP, out.Org, out.Country, out.City = parsed.IP, parsed.Org, parsed.Country, parsed.City
	check.Status, check.Severity = "ok", "info"
	check.Evidence = []string{fmt.Sprintf("出口 IP: %s；运营商/组织: %s；位置: %s %s（报告中默认脱敏）", out.IP, out.Org, out.Country, out.City)}
	check.Metrics = map[string]any{"enabled": true, "ip": out.IP, "org": out.Org, "country": out.Country, "city": out.City}
	check.DurationMs = time.Since(t0).Milliseconds()
	return out, check
}

func summarizeLocal(local LocalResult) string {
	if local.PrimaryInterface == nil {
		return "未检测到可用网络接口"
	}
	msg := fmt.Sprintf("主接口 %s（%s）", local.PrimaryInterface.Name, local.PrimaryInterface.Type)
	if local.WiFi != nil {
		msg += fmt.Sprintf("，Wi-Fi 信号 %d dBm，协商速率 %d Mbps", local.WiFi.SignalDBm, local.WiFi.LinkSpeedMbps)
	}
	if local.GatewayRTT != nil && local.GatewayRTT.Received > 0 {
		msg += fmt.Sprintf("，网关延迟 %.2f ms", local.GatewayRTT.AvgMs)
	}
	return msg
}

func summarizeDNS(d DNSResult) string {
	return fmt.Sprintf("DNS 对比完成：%d 个域名，失败 %d 项，慢 %d 项，不一致 %d 项", len(d.Domains), d.Failed, d.Slow, d.Inconsistent)
}

func summarizeProxy(p ProxyDetection) string {
	if p.Detected {
		return "检测到代理/VPN 相关特征（仅只读检测）"
	}
	return "未检测到代理/VPN"
}

func summarizeBufferbloat(b BufferbloatResult) string {
	if b.Grade == "unknown" {
		return "Bufferbloat 测量未完成"
	}
	return fmt.Sprintf("空闲 %.2f ms → 满载 %.2f ms（增量 %.2f ms，评级 %s）", b.IdleAvgMs, b.LoadedAvgMs, b.DeltaMs, b.Grade)
}

// 确保 speed 包在仅使用其类型时不被误删引用。
var _ = speed.Node{}
