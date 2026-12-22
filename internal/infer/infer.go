package infer

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/speed"
)

// Evaluate 运行全部规则并返回按严重程度排序的结论。
func Evaluate(in Input) []Finding {
	in.Thresholds = in.Thresholds.withDefaults()
	rules := []func(Input) (Finding, bool){
		ruleWiFiWeak,
		ruleWired100M,
		ruleDNSSlow,
		ruleProxyVPN,
		ruleBufferbloat,
		rulePacketLossLocal,
		rulePacketLossISP,
		ruleSingleVsMulti,
		rulePublicLatencyHigh,
		ruleHighConnections,
		ruleSpeedFailed,
	}
	var out []Finding
	for _, rule := range rules {
		if f, ok := rule(in); ok {
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return severityRank(out[i].Severity) > severityRank(out[j].Severity)
	})
	return out
}

func severityRank(s string) int {
	switch s {
	case "critical":
		return 3
	case "warn":
		return 2
	case "info":
		return 1
	default:
		return 0
	}
}

func ruleWiFiWeak(in Input) (Finding, bool) {
	if in.Diagnosis == nil || in.Diagnosis.Local == nil || in.Diagnosis.Local.WiFi == nil {
		return Finding{}, false
	}
	w := in.Diagnosis.Local.WiFi
	weak := w.SignalDBm <= in.Thresholds.WiFiWeakDBm
	fair := w.SignalDBm <= in.Thresholds.WiFiFairDBm
	lowSpeed := w.LinkSpeedMbps > 0 && w.LinkSpeedMbps < 300
	if !weak && !fair && !lowSpeed {
		return Finding{}, false
	}
	severity := "warn"
	confidence := "medium"
	if weak {
		confidence = "high"
	}
	if w.SignalDBm <= -85 || (w.LinkSpeedMbps > 0 && w.LinkSpeedMbps <= 72) {
		severity = "critical"
	}
	hypothesis := "Wi-Fi 信号弱或协商速率偏低，可能导致丢包、抖动和下载变慢。"
	if !weak && fair && lowSpeed {
		hypothesis = "Wi-Fi 协商速率偏低（信号一般），可能限制实际吞吐并增加延迟波动。"
	}
	evidence := []Evidence{
		{Label: "Wi-Fi 信号", Value: fmt.Sprintf("%d dBm（%d%%）", w.SignalDBm, w.SignalPct)},
		{Label: "协商速率", Value: fmt.Sprintf("%d Mbps", w.LinkSpeedMbps)},
		{Label: "频段/标准", Value: fmt.Sprintf("%s / %s", w.Band, w.Standard)},
	}
	if w.SSID != "" {
		evidence = append(evidence, Evidence{Label: "SSID", Value: w.SSID})
	}
	return Finding{
		ID:         "wifi_weak",
		RuleID:     "wifi_weak",
		Category:   "wifi",
		Hypothesis: hypothesis,
		Severity:   severity,
		Confidence: confidence,
		Evidence:   evidence,
		Metrics: map[string]any{
			"signal_dbm": w.SignalDBm, "signal_pct": w.SignalPct, "link_speed_mbps": w.LinkSpeedMbps,
			"band": w.Band, "standard": w.Standard,
		},
		Suggestion: Suggestion{
			Steps: []string{
				"尽量靠近路由器，减少墙体、金属和电器遮挡。",
				"如果路由器支持 5GHz，优先连接 5GHz 频段（覆盖不足时可保留 2.4GHz 作为备用）。",
				"在路由器管理页面手动更换信道：2.4GHz 优先 1/6/11，5GHz 选择干扰较少的信道。",
				"检查路由器天线方向与摆放位置，必要时考虑 Wi-Fi 扩展/Mesh。",
			},
			Risk:     "low",
			Commands: []string{"net-doctor diagnose --json"},
		},
	}, true
}

func ruleWired100M(in Input) (Finding, bool) {
	if in.Diagnosis == nil || in.Diagnosis.Local == nil {
		return Finding{}, false
	}
	local := in.Diagnosis.Local
	linkMbps := 0
	for _, iface := range local.Interfaces {
		if iface.Type == "ethernet" && iface.Up && iface.SpeedMbps > 0 && iface.SpeedMbps <= in.Thresholds.WiredSlowMbps {
			linkMbps = iface.SpeedMbps
			break
		}
	}
	if !local.Wired100M && linkMbps == 0 {
		return Finding{}, false
	}
	if linkMbps == 0 {
		linkMbps = in.Thresholds.WiredSlowMbps
	}
	measured := 0.0
	hasSpeed := false
	if in.Speed != nil && in.Speed.Download != nil {
		measured = in.Speed.Download.Multi.Mbps
		hasSpeed = true
	}
	if hasSpeed && (measured < in.Thresholds.WiredMeasuredMinMbps || measured > in.Thresholds.WiredMeasuredMaxMbps) {
		return Finding{}, false
	}
	confidence := "high"
	if !hasSpeed {
		confidence = "medium"
	}
	evidence := []Evidence{
		{Label: "有线协商速率", Value: fmt.Sprintf("%d Mbps", linkMbps)},
	}
	if hasSpeed {
		evidence = append(evidence, Evidence{Label: "实测下载（多连接）", Value: fmt.Sprintf("%.2f Mbps", measured)})
	}
	hypothesis := "有线链路协商在 100 Mbps，且实测下载接近百兆上限，可能存在百兆网线/网口瓶颈。"
	return Finding{
		ID:         "wired_100m",
		RuleID:     "wired_100m",
		Category:   "wired",
		Hypothesis: hypothesis,
		Severity:   "warn",
		Confidence: confidence,
		Evidence:   evidence,
		Metrics:    map[string]any{"link_speed_mbps": linkMbps, "download_mbps": measured},
		Suggestion: Suggestion{
			Steps: []string{
				"检查网线是否至少为 Cat5e/Cat6，并更换已知良好的千兆网线测试。",
				"确认路由器/交换机/光猫的对应端口支持千兆（1000M），避免插在百兆口。",
				"在系统网卡设置中确认速率协商为自动协商或 1.0 Gbps 全双工（只读检查后再手动修改）。",
			},
			Risk: "low",
			Commands: []string{
				"Windows: Get-NetAdapter | Select-Object Name,LinkSpeed,Status",
				"Linux: ethtool <网卡名>",
				"macOS: networksetup -getMedia <网卡名>",
			},
		},
	}, true
}

func ruleDNSSlow(in Input) (Finding, bool) {
	if in.Diagnosis == nil || in.Diagnosis.DNS == nil {
		return Finding{}, false
	}
	d := in.Diagnosis.DNS
	if d.Failed == 0 && d.Slow == 0 {
		return Finding{}, false
	}
	confidence := "medium"
	if d.Failed > 0 {
		confidence = "high"
	}
	var examples []string
	for _, domain := range d.Domains {
		if domain.SystemSlow || domain.SystemError != "" || domain.SlowResolvers > 0 || domain.FailedResolvers > 0 {
			detail := domain.Domain + ": "
			if domain.SystemError != "" {
				detail += "系统解析失败"
			} else if domain.SystemSlow {
				detail += fmt.Sprintf("系统解析慢(%.0fms)", domain.SystemDurationMs)
			}
			for _, rr := range domain.Resolvers {
				if rr.Error != "" {
					detail += fmt.Sprintf("，%s 失败", rr.Name)
				} else if rr.Slow {
					detail += fmt.Sprintf("，%s 慢(%.0fms)", rr.Name, rr.DurationMs)
				}
			}
			examples = append(examples, detail)
			if len(examples) >= 3 {
				break
			}
		}
	}
	evidence := []Evidence{
		{Label: "失败查询数", Value: fmt.Sprintf("%d", d.Failed)},
		{Label: "慢查询数", Value: fmt.Sprintf("%d", d.Slow)},
		{Label: "结果不一致域名数", Value: fmt.Sprintf("%d", d.Inconsistent)},
	}
	for _, ex := range examples {
		evidence = append(evidence, Evidence{Label: "示例", Value: ex})
	}
	return Finding{
		ID:         "dns_slow",
		RuleID:     "dns_slow",
		Category:   "dns",
		Hypothesis: "DNS 解析存在慢查询或超时，可能拖慢网页打开与连接建立速度。",
		Severity:   "warn",
		Confidence: confidence,
		Evidence:   evidence,
		Metrics:    map[string]any{"failed": d.Failed, "slow": d.Slow, "inconsistent": d.Inconsistent},
		Suggestion: Suggestion{
			Steps: []string{
				"先记录当前 DNS 配置（只读查看），确认是否需要更改。",
				"在系统网络设置或路由器 DHCP 设置中，手动填写低延迟公共 DNS（如 223.5.5.5、119.29.29.29 或 1.1.1.1），只选一个主用和一个备用。",
				"修改后重新运行 net-doctor diagnose，确认系统 DNS 与公共 DNS 均能快速解析。",
			},
			Risk: "medium",
			Commands: []string{
				"Windows: ipconfig /all",
				"Linux: cat /etc/resolv.conf",
				"macOS: scutil --dns",
				"验证: nslookup baidu.com",
			},
		},
	}, true
}

func ruleProxyVPN(in Input) (Finding, bool) {
	if in.Diagnosis == nil || in.Diagnosis.Proxy == nil || !in.Diagnosis.Proxy.Detected {
		return Finding{}, false
	}
	p := in.Diagnosis.Proxy
	evidence := []Evidence{}
	for _, e := range p.Env {
		if !strings.HasPrefix(strings.ToUpper(e.Name), "NO_PROXY") {
			evidence = append(evidence, Evidence{Label: "环境变量 " + e.Name, Value: e.Value})
		}
	}
	if p.SystemEnabled {
		evidence = append(evidence, Evidence{Label: "系统代理", Value: fmt.Sprintf("HTTP=%s HTTPS=%s PAC=%s", p.HTTPProxy, p.HTTPSProxy, p.AutoConfigURL)})
	}
	if len(p.TUNInterfaces) > 0 {
		evidence = append(evidence, Evidence{Label: "TUN/VPN 接口", Value: strings.Join(p.TUNInterfaces, ", ")})
	}
	if len(p.ListeningPorts) > 0 {
		evidence = append(evidence, Evidence{Label: "本地代理端口", Value: fmt.Sprintf("%v", p.ListeningPorts)})
	}
	if len(p.Processes) > 0 {
		evidence = append(evidence, Evidence{Label: "疑似进程", Value: strings.Join(p.Processes, ", ")})
	}
	if len(evidence) == 0 {
		evidence = append(evidence, Evidence{Label: "检测结果", Value: "检测到代理/VPN 特征"})
	}
	return Finding{
		ID:         "proxy_vpn",
		RuleID:     "proxy_vpn",
		Category:   "proxy",
		Hypothesis: "检测到代理或 VPN 正在使用，测速与延迟结果可能反映代理链路而非本机直连质量。",
		Severity:   "info",
		Confidence: "high",
		Evidence:   evidence,
		Metrics:    map[string]any{"system_enabled": p.SystemEnabled, "tun_count": len(p.TUNInterfaces), "listening_ports": p.ListeningPorts},
		Suggestion: Suggestion{
			Steps: []string{
				"分别对比“经代理”和“直连”两种方式的测速结果，判断瓶颈是否在代理/VPN 链路。",
				"如需直连测速，可临时退出代理/VPN 软件，或把配置 speed.use_env_proxy 设为 false（不改动系统代理设置）。",
				"如果必须使用代理，尽量选择距离更近、负载更低的节点。",
			},
			Risk: "low",
			Commands: []string{
				"Linux/macOS 临时直连: env -u HTTP_PROXY -u HTTPS_PROXY -u http_proxy -u https_proxy net-doctor speed",
				"对比结果: net-doctor speed --json",
			},
		},
	}, true
}

func ruleBufferbloat(in Input) (Finding, bool) {
	if in.Diagnosis == nil || in.Diagnosis.Bufferbloat == nil {
		return Finding{}, false
	}
	bb := in.Diagnosis.Bufferbloat
	if bb.Grade == "unknown" || bb.Grade == "" {
		return Finding{}, false
	}
	if bb.DeltaMs < in.Thresholds.BufferbloatModerateMs {
		return Finding{}, false
	}
	severity := "warn"
	if bb.DeltaMs >= in.Thresholds.BufferbloatSevereMs {
		severity = "critical"
	}
	return Finding{
		ID:         "bufferbloat",
		RuleID:     "bufferbloat",
		Category:   "bufferbloat",
		Hypothesis: "空闲时延迟正常，但下载满载时延迟明显升高，可能存在 Bufferbloat（缓冲区膨胀）。",
		Severity:   severity,
		Confidence: "high",
		Evidence: []Evidence{
			{Label: "空闲延迟", Value: fmt.Sprintf("%.2f ms", bb.IdleAvgMs)},
			{Label: "满载延迟", Value: fmt.Sprintf("%.2f ms", bb.LoadedAvgMs)},
			{Label: "延迟增量", Value: fmt.Sprintf("%+.2f ms（阈值 moderate=%dms, severe=%dms）", bb.DeltaMs, int(in.Thresholds.BufferbloatModerateMs), int(in.Thresholds.BufferbloatSevereMs))},
			{Label: "满载丢包", Value: fmt.Sprintf("%.1f%%", bb.LoadedLossPct)},
		},
		Metrics: map[string]any{"idle_avg_ms": bb.IdleAvgMs, "loaded_avg_ms": bb.LoadedAvgMs, "delta_ms": bb.DeltaMs, "grade": bb.Grade},
		Suggestion: Suggestion{
			Steps: []string{
				"在路由器启用 QoS/SQM（如 fq_codel、cake 或厂商的“智能限速/游戏加速”），把带宽限制在实测值的 85%–95%。",
				"如果路由器不支持 SQM，可限制下载/上传总带宽，避免满载占满缓冲。",
				"大流量下载/备份时，避免同时进行视频会议或在线游戏。",
			},
			Risk: "medium",
			Commands: []string{
				"Linux 查看队列规则: tc qdisc show",
				"OpenWrt: 在 LuCI 的 SQM/QoS 页面手动配置",
			},
		},
	}, true
}

func rulePacketLossLocal(in Input) (Finding, bool) {
	var evidence []Evidence
	trigger := false
	maxLoss := 0.0
	confidence := "medium"

	if in.Diagnosis != nil && in.Diagnosis.Local != nil && in.Diagnosis.Local.GatewayRTT != nil {
		gw := in.Diagnosis.Local.GatewayRTT
		if gw.Sent > 0 {
			evidence = append(evidence, Evidence{Label: "网关丢包", Value: fmt.Sprintf("%.1f%%（%d/%d 成功）", gw.LossPct, gw.Received, gw.Sent)})
			if gw.LossPct >= in.Thresholds.LossWarnPct {
				trigger = true
				confidence = "high"
				maxLoss = maxFloat(maxLoss, gw.LossPct)
			}
		}
	}
	if in.Diagnosis != nil && in.Diagnosis.Route != nil && in.Diagnosis.Route.FirstTimeoutHop != nil && in.Diagnosis.Route.FirstTimeoutHop.Hop == 1 && !in.Diagnosis.Route.ICMPBlocked {
		trigger = true
		confidence = "high"
		evidence = append(evidence, Evidence{Label: "Traceroute 第一跳", Value: "超时/无响应"})
	}
	if in.Speed != nil {
		if gw := latencyTarget(in.Speed, "gateway"); gw != nil && gw.Sent > 0 {
			evidence = append(evidence, Evidence{Label: "测速网关丢包", Value: fmt.Sprintf("%.1f%%（%d/%d 成功）", gw.LossPct, gw.Received, gw.Sent)})
			if gw.LossPct >= in.Thresholds.LossWarnPct {
				trigger = true
				confidence = "high"
				maxLoss = maxFloat(maxLoss, gw.LossPct)
			}
		}
	}
	if !trigger {
		return Finding{}, false
	}
	severity := "warn"
	if maxLoss >= in.Thresholds.LossCriticalPct {
		severity = "critical"
	}
	if in.Diagnosis != nil && in.Diagnosis.Local != nil && in.Diagnosis.Local.WiFi != nil {
		w := in.Diagnosis.Local.WiFi
		evidence = append(evidence, Evidence{Label: "Wi-Fi 信号", Value: fmt.Sprintf("%d dBm（%d Mbps）", w.SignalDBm, w.LinkSpeedMbps)})
	}
	gateway := ""
	if in.Diagnosis != nil && in.Diagnosis.Local != nil {
		gateway = in.Diagnosis.Local.Gateway
	}
	cmd := "ping -c 10 " + firstNonEmpty(gateway, "<网关IP>")
	if strings.Contains(strings.ToLower(cmd), "windows") {
		cmd = "ping -n 10 " + firstNonEmpty(gateway, "<网关IP>")
	}
	return Finding{
		ID:         "packet_loss_local",
		RuleID:     "packet_loss_local",
		Category:   "loss",
		Hypothesis: "丢包集中在网关/第一跳或 Wi-Fi 链路，问题更可能出在本地链路（网线、Wi-Fi 信号、路由器接口）。",
		Severity:   severity,
		Confidence: confidence,
		Evidence:   evidence,
		Metrics:    map[string]any{"max_local_loss_pct": maxLoss},
		Suggestion: Suggestion{
			Steps: []string{
				"检查网线是否松动/破损，尝试更换网线或路由器端口。",
				"如果使用 Wi-Fi：靠近路由器、切换到 5GHz、更换信道，减少干扰。",
				"重启路由器/光猫后复测；仍持续丢包再考虑更换路由器。",
			},
			Risk:     "low",
			Commands: []string{cmd, "net-doctor diagnose --json"},
		},
	}, true
}

func rulePacketLossISP(in Input) (Finding, bool) {
	gatewayLoss := 0.0
	haveGateway := false
	if in.Diagnosis != nil && in.Diagnosis.Local != nil && in.Diagnosis.Local.GatewayRTT != nil && in.Diagnosis.Local.GatewayRTT.Sent > 0 {
		gatewayLoss = in.Diagnosis.Local.GatewayRTT.LossPct
		haveGateway = true
	} else if in.Speed != nil {
		if gw := latencyTarget(in.Speed, "gateway"); gw != nil && gw.Sent > 0 {
			gatewayLoss = gw.LossPct
			haveGateway = true
		}
	}
	publicLoss := 0.0
	havePublic := false
	var pub *speed.LatencyTarget
	if in.Speed != nil {
		pub = latencyTarget(in.Speed, "public")
		if pub != nil && pub.Sent > 0 {
			publicLoss = pub.LossPct
			havePublic = true
		}
	}
	laterHopLoss := false
	var laterHop int
	if in.Diagnosis != nil && in.Diagnosis.Route != nil && !in.Diagnosis.Route.ICMPBlocked && in.Diagnosis.Route.FirstTimeoutHop != nil && in.Diagnosis.Route.FirstTimeoutHop.Hop > 1 {
		laterHopLoss = true
		laterHop = in.Diagnosis.Route.FirstTimeoutHop.Hop
	}
	publicLossHigh := havePublic && publicLoss >= in.Thresholds.LossWarnPct && (!haveGateway || gatewayLoss < in.Thresholds.LossWarnPct)
	if !publicLossHigh && !laterHopLoss {
		return Finding{}, false
	}
	confidence := "medium"
	if publicLossHigh && haveGateway && gatewayLoss < in.Thresholds.LossWarnPct {
		confidence = "high"
	}
	severity := "warn"
	if publicLossHigh && publicLoss >= in.Thresholds.LossCriticalPct {
		severity = "critical"
	}
	evidence := []Evidence{}
	if havePublic {
		evidence = append(evidence, Evidence{Label: "公共节点丢包", Value: fmt.Sprintf("%.1f%%（%d/%d 成功）", publicLoss, pub.Received, pub.Sent)})
	}
	if haveGateway {
		evidence = append(evidence, Evidence{Label: "网关丢包", Value: fmt.Sprintf("%.1f%%", gatewayLoss)})
	}
	if laterHopLoss {
		evidence = append(evidence, Evidence{Label: "Traceroute 后续跳", Value: fmt.Sprintf("第 %d 跳超时（ICMP 可能被过滤，需结合复测判断）", laterHop)})
	}
	return Finding{
		ID:         "packet_loss_isp",
		RuleID:     "packet_loss_isp",
		Category:   "loss",
		Hypothesis: "网关/第一跳正常但公网或后续跳出现丢包，问题可能出在运营商线路或出口方向。",
		Severity:   severity,
		Confidence: confidence,
		Evidence:   evidence,
		Metrics:    map[string]any{"public_loss_pct": publicLoss, "gateway_loss_pct": gatewayLoss, "later_hop": laterHop},
		Suggestion: Suggestion{
			Steps: []string{
				"在不同时段复测并保留报告，确认丢包是否稳定出现。",
				"检查光猫信号/告警灯，重启光猫和路由器后再测。",
				"若网关正常而公网持续丢包，携带报告联系运营商报修线路。",
			},
			Risk:     "low",
			Commands: []string{"ping -c 20 1.1.1.1", "traceroute 1.1.1.1", "net-doctor report --format html -o report.html"},
		},
	}, true
}

func ruleSingleVsMulti(in Input) (Finding, bool) {
	if in.Speed == nil || in.Speed.Download == nil {
		return Finding{}, false
	}
	d := in.Speed.Download
	if d.Single == nil || d.Single.Mbps <= 0 || d.Multi.Mbps <= 0 {
		return Finding{}, false
	}
	ratio := d.Single.Mbps / d.Multi.Mbps
	if ratio > in.Thresholds.SingleToMultiRatioWarn || d.Multi.Mbps < 10 {
		return Finding{}, false
	}
	return Finding{
		ID:         "single_vs_multi",
		RuleID:     "single_vs_multi",
		Category:   "throughput",
		Hypothesis: "单连接下载明显慢于多连接，可能存在单连接限速、高延迟或并发瓶颈（也可能是服务器侧限制）。",
		Severity:   "info",
		Confidence: "medium",
		Evidence: []Evidence{
			{Label: "单连接下载", Value: fmt.Sprintf("%.2f Mbps", d.Single.Mbps)},
			{Label: "多连接下载", Value: fmt.Sprintf("%.2f Mbps（%d 连接）", d.Multi.Mbps, d.Multi.Connections)},
			{Label: "单/多连接比", Value: fmt.Sprintf("%.1f%%（阈值 %.0f%%）", ratio*100, in.Thresholds.SingleToMultiRatioWarn*100)},
		},
		Metrics: map[string]any{"single_mbps": d.Single.Mbps, "multi_mbps": d.Multi.Mbps, "ratio": ratio},
		Suggestion: Suggestion{
			Steps: []string{
				"更换不同测速节点/服务器复测，排除服务器侧单连接限速。",
				"检查路由器 QoS/流控或运营商是否对单连接限速。",
				"需要大文件下载时，可使用多线程下载工具验证并发收益（注意来源合法）。",
			},
			Risk:     "low",
			Commands: []string{"net-doctor speed --connections 4 --single"},
		},
	}, true
}

func rulePublicLatencyHigh(in Input) (Finding, bool) {
	if in.Speed == nil {
		return Finding{}, false
	}
	pub := latencyTarget(in.Speed, "public")
	if pub == nil || pub.Received == 0 {
		return Finding{}, false
	}
	high := pub.AvgMs >= in.Thresholds.PublicLatencyHighMs || pub.P95Ms >= in.Thresholds.PublicP95HighMs
	if !high {
		return Finding{}, false
	}
	gwAvg := 0.0
	haveGateway := false
	if in.Diagnosis != nil && in.Diagnosis.Local != nil && in.Diagnosis.Local.GatewayRTT != nil && in.Diagnosis.Local.GatewayRTT.Received > 0 {
		gwAvg = in.Diagnosis.Local.GatewayRTT.AvgMs
		haveGateway = true
	} else if gw := latencyTarget(in.Speed, "gateway"); gw != nil && gw.Received > 0 {
		gwAvg = gw.AvgMs
		haveGateway = true
	}
	if !haveGateway || gwAvg > in.Thresholds.GatewayLatencyHighMs {
		return Finding{}, false
	}
	severity := "info"
	if pub.AvgMs >= in.Thresholds.PublicLatencyHighMs*2 || pub.P95Ms >= in.Thresholds.PublicP95HighMs*2 {
		severity = "warn"
	}
	confidence := "high"
	if pub.AvgMs < in.Thresholds.PublicLatencyHighMs {
		confidence = "medium"
	}
	return Finding{
		ID:         "public_latency_high",
		RuleID:     "public_latency_high",
		Category:   "latency",
		Hypothesis: "网关延迟正常但公网延迟偏高，瓶颈更可能在出口、运营商方向或目标服务器方向。",
		Severity:   severity,
		Confidence: confidence,
		Evidence: []Evidence{
			{Label: "网关平均延迟", Value: fmt.Sprintf("%.2f ms", gwAvg)},
			{Label: "公网平均延迟", Value: fmt.Sprintf("%.2f ms", pub.AvgMs)},
			{Label: "公网 P95/抖动", Value: fmt.Sprintf("%.2f ms / %.2f ms", pub.P95Ms, pub.JitterMs)},
			{Label: "公网丢包", Value: fmt.Sprintf("%.1f%%", pub.LossPct)},
		},
		Metrics: map[string]any{"gateway_avg_ms": gwAvg, "public_avg_ms": pub.AvgMs, "public_p95_ms": pub.P95Ms},
		Suggestion: Suggestion{
			Steps: []string{
				"更换不同公共测速节点/目标复测，判断是否只是单个目标距离较远。",
				"检查是否启用了代理/VPN；代理链路通常会增加公网延迟。",
				"若多个公网目标延迟都高而网关正常，可联系运营商检查出口线路。",
			},
			Risk:     "low",
			Commands: []string{"net-doctor speed --json", "net-doctor diagnose --json"},
		},
	}, true
}

func ruleHighConnections(in Input) (Finding, bool) {
	if in.Diagnosis == nil || in.Diagnosis.Connections == nil {
		return Finding{}, false
	}
	c := in.Diagnosis.Connections
	if c.Total < in.Thresholds.ConnectionsWarn {
		return Finding{}, false
	}
	severity := "warn"
	if c.Total >= in.Thresholds.ConnectionsCritical {
		severity = "critical"
	}
	evidence := []Evidence{
		{Label: "TCP 连接总数", Value: fmt.Sprintf("%d（警告阈值 %d）", c.Total, in.Thresholds.ConnectionsWarn)},
	}
	for _, p := range c.Top {
		evidence = append(evidence, Evidence{Label: fmt.Sprintf("进程 %s(%d)", p.Name, p.PID), Value: fmt.Sprintf("%d 条连接", p.Count)})
	}
	if c.Degraded && c.Note != "" {
		evidence = append(evidence, Evidence{Label: "降级说明", Value: c.Note})
	}
	return Finding{
		ID:         "high_connections",
		RuleID:     "high_connections",
		Category:   "connections",
		Hypothesis: "本机 TCP 连接数异常偏高，可能存在下载、P2P、同步或异常程序占用网络资源。",
		Severity:   severity,
		Confidence: "high",
		Evidence:   evidence,
		Metrics:    map[string]any{"total": c.Total, "states": c.States, "top": c.Top},
		Suggestion: Suggestion{
			Steps: []string{
				"查看 Top 进程，确认是否为浏览器、下载工具、网盘同步或 P2P 软件。",
				"关闭不需要的后台下载/同步/P2P 程序后重新体检。",
				"若发现未知进程持续建立大量连接，使用安全软件排查。",
			},
			Risk: "low",
			Commands: []string{
				"Windows: Get-NetTCPConnection | Group-Object OwningProcess | Sort-Object Count -Descending | Select-Object -First 10",
				"Linux: ss -tanp",
				"macOS: lsof -nP -iTCP",
			},
		},
	}, true
}

func ruleSpeedFailed(in Input) (Finding, bool) {
	var reasons []string
	if in.Speed == nil {
		reasons = append(reasons, "未获得测速结果")
	} else {
		reasons = append(reasons, in.Speed.Failures...)
		if in.Speed.Node.Name == "" && len(in.Speed.Failures) == 0 {
			reasons = append(reasons, "未选中可用测速节点")
		}
	}
	if len(reasons) == 0 {
		return Finding{}, false
	}

	var diag *diagnose.Result
	if in.Diagnosis != nil {
		diag = in.Diagnosis
	}
	evidence := []Evidence{
		{Label: "失败原因", Value: strings.Join(reasons, "；")},
	}
	if diag == nil {
		return Finding{
			ID:         "speed_failed",
			RuleID:     "speed_failed",
			Category:   "speed",
			Hypothesis: "测速失败，且缺少本机诊断信息，无法区分“本地没网”与“测速节点不可用”。",
			Severity:   "warn",
			Confidence: "low",
			Evidence:   evidence,
			Suggestion: Suggestion{
				Steps: []string{
					"先运行 net-doctor diagnose 检查本机接口、网关与 DNS。",
					"确认本机可以正常打开网页后，再更换测速节点重试。",
				},
				Risk:     "low",
				Commands: []string{"net-doctor diagnose --json"},
			},
		}, true
	}

	localHasIP := diag.Local != nil && diag.Local.PrimaryInterface != nil
	gatewayOK := diag.Local != nil && diag.Local.GatewayRTT != nil && diag.Local.GatewayRTT.Received > 0
	dnsSystemOK := false
	if diag.DNS != nil {
		for _, d := range diag.DNS.Domains {
			if d.SystemError == "" && len(d.SystemIPs) > 0 {
				dnsSystemOK = true
				break
			}
		}
	}
	if diag.Local != nil && diag.Local.PrimaryInterface != nil {
		iface := diag.Local.PrimaryInterface
		evidence = append(evidence, Evidence{Label: "本机接口", Value: fmt.Sprintf("%s（%s，IP %s）", iface.Name, iface.Type, strings.Join(iface.IPv4, ", "))})
	} else {
		evidence = append(evidence, Evidence{Label: "本机接口", Value: "未检测到可用接口/IP"})
	}
	if diag.Local != nil && diag.Local.Gateway != "" {
		gwState := "无响应"
		if gatewayOK {
			gwState = "可达"
		}
		evidence = append(evidence, Evidence{Label: "网关 " + diag.Local.Gateway, Value: gwState})
	}
	evidence = append(evidence, Evidence{Label: "系统 DNS", Value: fmt.Sprintf("可用=%v", dnsSystemOK)})

	switch {
	case !localHasIP:
		return Finding{
			ID:         "speed_failed",
			RuleID:     "speed_failed",
			Category:   "speed",
			Hypothesis: "本机未连接到可用网络（没有有效网络接口/IP），测速失败更可能是本地没网。",
			Severity:   "critical",
			Confidence: "high",
			Evidence:   evidence,
			Suggestion: Suggestion{
				Steps: []string{
					"检查网线/Wi-Fi 是否连接，确认已获取 IP 地址。",
					"检查路由器/光猫是否正常工作，重新连接网络后再试。",
				},
				Risk: "low",
				Commands: []string{
					"Windows: ipconfig /all",
					"Linux: ip addr",
					"macOS: ifconfig",
				},
			},
		}, true
	case gatewayOK || dnsSystemOK:
		confidence := "high"
		if !gatewayOK {
			confidence = "medium"
		}
		return Finding{
			ID:         "speed_failed",
			RuleID:     "speed_failed",
			Category:   "speed",
			Hypothesis: "本机网络接口与网关/DNS 基本正常，测速失败更可能是测速节点不可达或节点故障，而不是本机断网。",
			Severity:   "warn",
			Confidence: confidence,
			Evidence:   evidence,
			Suggestion: Suggestion{
				Steps: []string{
					"更换测速节点（修改配置 speed.nodes）或稍后重试。",
					"检查本机代理/防火墙是否拦截了测速节点。",
					"可启动自建测速节点（net-doctor server）验证局域网带宽。",
				},
				Risk:     "low",
				Commands: []string{"net-doctor server --port 7789", "net-doctor speed --json"},
			},
		}, true
	default:
		return Finding{
			ID:         "speed_failed",
			RuleID:     "speed_failed",
			Category:   "speed",
			Hypothesis: "测速失败，且网关探测也无响应，难以区分本地断网与测速节点不可用。",
			Severity:   "warn",
			Confidence: "low",
			Evidence:   evidence,
			Suggestion: Suggestion{
				Steps: []string{
					"先确认本机是否能访问网关与网页；必要时重启路由器/光猫。",
					"本地网络确认正常后，更换测速节点重试。",
				},
				Risk:     "low",
				Commands: []string{"net-doctor diagnose --json", "net-doctor speed --json"},
			},
		}, true
	}
}

func latencyTarget(res *speed.Result, kind string) *speed.LatencyTarget {
	if res == nil || res.Latency == nil {
		return nil
	}
	for i := range res.Latency.Targets {
		if res.Latency.Targets[i].Kind == kind {
			return &res.Latency.Targets[i]
		}
	}
	return nil
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
