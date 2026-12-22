package infer

import (
	"strings"
	"testing"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

func findFinding(findings []Finding, id string) *Finding {
	for i := range findings {
		if findings[i].ID == id {
			return &findings[i]
		}
	}
	return nil
}

func TestRuleWiFiWeak(t *testing.T) {
	diag := &diagnose.Result{Local: &diagnose.LocalResult{WiFi: &sysinfo.WirelessInfo{SSID: "Home", SignalDBm: -80, SignalPct: 40, LinkSpeedMbps: 72, Band: "2.4GHz", Standard: "Wi-Fi 4"}}}
	findings := Evaluate(Input{Diagnosis: diag})
	f := findFinding(findings, "wifi_weak")
	if f == nil {
		t.Fatal("弱 Wi-Fi 信号应命中 wifi_weak")
	}
	if f.Severity != "critical" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "Wi-Fi") || len(f.Suggestion.Steps) == 0 || f.Suggestion.Risk == "" {
		t.Errorf("结论/建议不完整: %+v", f)
	}
	if len(f.Evidence) == 0 {
		t.Error("应包含原始证据")
	}

	good := &diagnose.Result{Local: &diagnose.LocalResult{WiFi: &sysinfo.WirelessInfo{SignalDBm: -50, SignalPct: 100, LinkSpeedMbps: 866, Band: "5GHz", Standard: "Wi-Fi 5"}}}
	if findFinding(Evaluate(Input{Diagnosis: good}), "wifi_weak") != nil {
		t.Error("信号良好时不应命中 wifi_weak")
	}
}

func TestRuleWired100M(t *testing.T) {
	diag := &diagnose.Result{Local: &diagnose.LocalResult{
		Wired100M:  true,
		Interfaces: []sysinfo.InterfaceInfo{{Name: "eth0", Type: "ethernet", Up: true, SpeedMbps: 100}},
	}}
	spd := &speed.Result{Download: &speed.DownloadResult{Multi: speed.ThroughputResult{Mbps: 94}}}
	f := findFinding(Evaluate(Input{Diagnosis: diag, Speed: spd}), "wired_100m")
	if f == nil {
		t.Fatal("百兆协商 + 实测 94 Mbps 应命中 wired_100m")
	}
	if f.Severity != "warn" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "100 Mbps") || len(f.Suggestion.Steps) == 0 {
		t.Errorf("结论/建议异常: %+v", f)
	}

	fast := &speed.Result{Download: &speed.DownloadResult{Multi: speed.ThroughputResult{Mbps: 300}}}
	if findFinding(Evaluate(Input{Diagnosis: diag, Speed: fast}), "wired_100m") != nil {
		t.Error("实测 300 Mbps 时不应命中 wired_100m")
	}
}

func TestRuleDNSSlow(t *testing.T) {
	diag := &diagnose.Result{DNS: &diagnose.DNSResult{
		Failed: 1, Slow: 2,
		Domains: []diagnose.DNSDomainResult{{
			Domain: "baidu.com", SystemSlow: true, SystemDurationMs: 1200,
			Resolvers: []diagnose.DNSResolverResult{{Name: "AliDNS", Error: "timeout"}},
		}},
	}}
	f := findFinding(Evaluate(Input{Diagnosis: diag}), "dns_slow")
	if f == nil {
		t.Fatal("DNS 慢/失败应命中 dns_slow")
	}
	if f.Severity != "warn" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "DNS") || f.Suggestion.Risk != "medium" {
		t.Errorf("结论/建议异常: %+v", f)
	}

	clean := &diagnose.Result{DNS: &diagnose.DNSResult{Domains: []diagnose.DNSDomainResult{{Domain: "baidu.com"}}}}
	if findFinding(Evaluate(Input{Diagnosis: clean}), "dns_slow") != nil {
		t.Error("DNS 正常时不应命中 dns_slow")
	}
}

func TestRuleProxyVPN(t *testing.T) {
	diag := &diagnose.Result{Proxy: &diagnose.ProxyDetection{
		Detected:      true,
		Env:           []sysinfo.EnvProxy{{Name: "HTTPS_PROXY", Value: "http://127.0.0.1:7890"}},
		TUNInterfaces: []string{"tun0"},
	}}
	f := findFinding(Evaluate(Input{Diagnosis: diag}), "proxy_vpn")
	if f == nil {
		t.Fatal("代理/VPN 应命中 proxy_vpn")
	}
	if f.Severity != "info" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "代理") || len(f.Evidence) < 2 {
		t.Errorf("结论/证据异常: %+v", f)
	}

	none := &diagnose.Result{Proxy: &diagnose.ProxyDetection{Detected: false}}
	if findFinding(Evaluate(Input{Diagnosis: none}), "proxy_vpn") != nil {
		t.Error("未检测到代理时不应命中 proxy_vpn")
	}
}

func TestRuleBufferbloat(t *testing.T) {
	diag := &diagnose.Result{Bufferbloat: &diagnose.BufferbloatResult{Grade: "severe", IdleAvgMs: 10, LoadedAvgMs: 130, DeltaMs: 120, LoadedLossPct: 0}}
	f := findFinding(Evaluate(Input{Diagnosis: diag}), "bufferbloat")
	if f == nil {
		t.Fatal("严重 Bufferbloat 应命中")
	}
	if f.Severity != "critical" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if len(f.Suggestion.Steps) == 0 || f.Suggestion.Risk != "medium" {
		t.Errorf("建议异常: %+v", f.Suggestion)
	}

	good := &diagnose.Result{Bufferbloat: &diagnose.BufferbloatResult{Grade: "good", IdleAvgMs: 10, LoadedAvgMs: 15, DeltaMs: 5}}
	if findFinding(Evaluate(Input{Diagnosis: good}), "bufferbloat") != nil {
		t.Error("增量很小时不应命中 bufferbloat")
	}
}

func TestRulePacketLossLocal(t *testing.T) {
	diag := &diagnose.Result{
		Local: &diagnose.LocalResult{
			Gateway:    "192.168.1.1",
			GatewayRTT: &diagnose.GatewayRTT{Sent: 10, Received: 9, LossPct: 10},
			WiFi:       &sysinfo.WirelessInfo{SignalDBm: -72, LinkSpeedMbps: 144},
		},
	}
	f := findFinding(Evaluate(Input{Diagnosis: diag}), "packet_loss_local")
	if f == nil {
		t.Fatal("网关丢包应命中 packet_loss_local")
	}
	if f.Severity != "warn" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "本地链路") {
		t.Errorf("hypothesis = %q", f.Hypothesis)
	}
	if len(f.Suggestion.Commands) == 0 || !strings.Contains(f.Suggestion.Commands[0], "192.168.1.1") {
		t.Errorf("应给出可复制网关探测命令: %+v", f.Suggestion.Commands)
	}

	// 第一跳超时也命中
	routeDiag := &diagnose.Result{Route: &diagnose.RouteResult{FirstTimeoutHop: &sysinfo.TracerouteHop{Hop: 1, Timeout: true}}}
	if findFinding(Evaluate(Input{Diagnosis: routeDiag}), "packet_loss_local") == nil {
		t.Error("第一跳超时应命中 packet_loss_local")
	}

	clean := &diagnose.Result{Local: &diagnose.LocalResult{GatewayRTT: &diagnose.GatewayRTT{Sent: 10, Received: 10, LossPct: 0}}}
	if findFinding(Evaluate(Input{Diagnosis: clean}), "packet_loss_local") != nil {
		t.Error("无丢包时不应命中")
	}
}

func TestRulePacketLossISP(t *testing.T) {
	diag := &diagnose.Result{Local: &diagnose.LocalResult{GatewayRTT: &diagnose.GatewayRTT{Sent: 10, Received: 10, LossPct: 0}}}
	spd := &speed.Result{Latency: &speed.LatencyResult{Targets: []speed.LatencyTarget{
		{Name: "网关", Kind: "gateway", Sent: 10, Received: 10, LossPct: 0},
		{Name: "公共", Kind: "public", Sent: 10, Received: 8, LossPct: 20},
	}}}
	f := findFinding(Evaluate(Input{Diagnosis: diag, Speed: spd}), "packet_loss_isp")
	if f == nil {
		t.Fatal("网关正常而公网丢包应命中 packet_loss_isp")
	}
	if f.Severity != "critical" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "运营商") {
		t.Errorf("hypothesis = %q", f.Hypothesis)
	}

	// ICMP 全超时不应误报为运营商丢包
	blocked := &diagnose.Result{Route: &diagnose.RouteResult{ICMPBlocked: true, FirstTimeoutHop: &sysinfo.TracerouteHop{Hop: 2, Timeout: true}}}
	if findFinding(Evaluate(Input{Diagnosis: blocked}), "packet_loss_isp") != nil {
		t.Error("ICMP 被屏蔽时不应命中 packet_loss_isp")
	}
}

func TestRuleSingleVsMulti(t *testing.T) {
	spd := &speed.Result{Download: &speed.DownloadResult{
		Multi:  speed.ThroughputResult{Connections: 4, Mbps: 100},
		Single: &speed.ThroughputResult{Connections: 1, Mbps: 20},
	}}
	f := findFinding(Evaluate(Input{Speed: spd}), "single_vs_multi")
	if f == nil {
		t.Fatal("单连接远慢于多连接应命中")
	}
	if f.Severity != "info" || f.Confidence != "medium" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "服务器侧") {
		t.Errorf("应注明也可能是服务器侧限制: %q", f.Hypothesis)
	}

	normal := &speed.Result{Download: &speed.DownloadResult{
		Multi:  speed.ThroughputResult{Connections: 4, Mbps: 100},
		Single: &speed.ThroughputResult{Connections: 1, Mbps: 80},
	}}
	if findFinding(Evaluate(Input{Speed: normal}), "single_vs_multi") != nil {
		t.Error("单/多连接接近时不应命中")
	}
}

func TestRulePublicLatencyHigh(t *testing.T) {
	diag := &diagnose.Result{Local: &diagnose.LocalResult{GatewayRTT: &diagnose.GatewayRTT{Received: 3, AvgMs: 3}}}
	spd := &speed.Result{Latency: &speed.LatencyResult{Targets: []speed.LatencyTarget{
		{Kind: "gateway", Received: 3, AvgMs: 3},
		{Kind: "public", Sent: 10, Received: 10, AvgMs: 350, P95Ms: 500, JitterMs: 50, LossPct: 0},
	}}}
	f := findFinding(Evaluate(Input{Diagnosis: diag, Speed: spd}), "public_latency_high")
	if f == nil {
		t.Fatal("网关正常但公网延迟高应命中")
	}
	if f.Severity != "warn" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if !strings.Contains(f.Hypothesis, "出口") && !strings.Contains(f.Hypothesis, "运营商") {
		t.Errorf("hypothesis = %q", f.Hypothesis)
	}

	// 网关也高时不应命中
	diagBadGW := &diagnose.Result{Local: &diagnose.LocalResult{GatewayRTT: &diagnose.GatewayRTT{Received: 3, AvgMs: 80}}}
	if findFinding(Evaluate(Input{Diagnosis: diagBadGW, Speed: spd}), "public_latency_high") != nil {
		t.Error("网关延迟也高时不应命中 public_latency_high")
	}
}

func TestRuleHighConnections(t *testing.T) {
	diag := &diagnose.Result{Connections: &diagnose.ConnectionsResult{
		ConnectionsInfo: sysinfo.ConnectionsInfo{Total: 600, Top: []sysinfo.ProcessConnections{{Name: "chrome", PID: 1, Count: 400}}},
	}}
	f := findFinding(Evaluate(Input{Diagnosis: diag}), "high_connections")
	if f == nil {
		t.Fatal("连接数超过阈值应命中")
	}
	if f.Severity != "warn" || f.Confidence != "high" {
		t.Errorf("severity/confidence = %s/%s", f.Severity, f.Confidence)
	}
	if len(f.Suggestion.Steps) == 0 {
		t.Error("应给出排查步骤")
	}

	critical := &diagnose.Result{Connections: &diagnose.ConnectionsResult{ConnectionsInfo: sysinfo.ConnectionsInfo{Total: 2000}}}
	if f := findFinding(Evaluate(Input{Diagnosis: critical}), "high_connections"); f == nil || f.Severity != "critical" {
		t.Errorf("超高连接数应为 critical: %+v", f)
	}
	low := &diagnose.Result{Connections: &diagnose.ConnectionsResult{ConnectionsInfo: sysinfo.ConnectionsInfo{Total: 50}}}
	if findFinding(Evaluate(Input{Diagnosis: low}), "high_connections") != nil {
		t.Error("连接数正常时不应命中")
	}
}

func TestRuleSpeedFailed(t *testing.T) {
	failSpeed := &speed.Result{Failures: []string{"所有测速节点均不可达"}, Node: speed.Node{}}

	t.Run("本地没网", func(t *testing.T) {
		diag := &diagnose.Result{Local: &diagnose.LocalResult{}}
		f := findFinding(Evaluate(Input{Diagnosis: diag, Speed: failSpeed}), "speed_failed")
		if f == nil || f.Severity != "critical" || f.Confidence != "high" {
			t.Fatalf("应判定本地没网: %+v", f)
		}
		if !strings.Contains(f.Hypothesis, "本地没网") {
			t.Errorf("hypothesis = %q", f.Hypothesis)
		}
	})

	t.Run("节点不可用", func(t *testing.T) {
		diag := &diagnose.Result{Local: &diagnose.LocalResult{
			PrimaryInterface: &sysinfo.InterfaceInfo{Name: "eth0", Type: "ethernet", IPv4: []string{"192.168.1.10"}},
			Gateway:          "192.168.1.1",
			GatewayRTT:       &diagnose.GatewayRTT{Sent: 3, Received: 3, AvgMs: 2},
		}}
		f := findFinding(Evaluate(Input{Diagnosis: diag, Speed: failSpeed}), "speed_failed")
		if f == nil || f.Severity != "warn" || f.Confidence != "high" {
			t.Fatalf("应判定节点不可用: %+v", f)
		}
		if !strings.Contains(f.Hypothesis, "测速节点") {
			t.Errorf("hypothesis = %q", f.Hypothesis)
		}
	})

	t.Run("无法区分", func(t *testing.T) {
		diag := &diagnose.Result{Local: &diagnose.LocalResult{
			PrimaryInterface: &sysinfo.InterfaceInfo{Name: "eth0", Type: "ethernet", IPv4: []string{"192.168.1.10"}},
			GatewayRTT:       &diagnose.GatewayRTT{Sent: 1, Received: 0, LossPct: 100},
		}}
		f := findFinding(Evaluate(Input{Diagnosis: diag, Speed: failSpeed}), "speed_failed")
		if f == nil || f.Confidence != "low" {
			t.Fatalf("网关也无响应时应为低置信度: %+v", f)
		}
	})

	t.Run("无失败不命中", func(t *testing.T) {
		okSpeed := &speed.Result{Node: speed.Node{Name: "cloudflare"}}
		if findFinding(Evaluate(Input{Speed: okSpeed}), "speed_failed") != nil {
			t.Error("测速成功时不应命中 speed_failed")
		}
	})
}

func TestEvaluateSortsBySeverity(t *testing.T) {
	diag := &diagnose.Result{
		Local: &diagnose.LocalResult{
			WiFi:       &sysinfo.WirelessInfo{SignalDBm: -80, LinkSpeedMbps: 72},
			GatewayRTT: &diagnose.GatewayRTT{Sent: 10, Received: 10, LossPct: 0},
		},
		Proxy:       &diagnose.ProxyDetection{Detected: true},
		Bufferbloat: &diagnose.BufferbloatResult{Grade: "severe", IdleAvgMs: 10, LoadedAvgMs: 130, DeltaMs: 120},
	}
	findings := Evaluate(Input{Diagnosis: diag})
	if len(findings) < 3 {
		t.Fatalf("期望至少 3 条结论: %+v", findings)
	}
	ranks := []int{}
	for _, f := range findings {
		ranks = append(ranks, severityRank(f.Severity))
	}
	for i := 1; i < len(ranks); i++ {
		if ranks[i] > ranks[i-1] {
			t.Errorf("结论未按严重程度排序: %v", ranks)
		}
	}
}
