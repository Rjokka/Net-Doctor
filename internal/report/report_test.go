package report

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

func TestComputeSummary(t *testing.T) {
	diag := &diagnose.Result{
		Local: &diagnose.LocalResult{
			PrimaryInterface: &sysinfo.InterfaceInfo{Name: "eth0", Type: "ethernet", IPv4: []string{"192.168.1.2"}},
			WiFi:             &sysinfo.WirelessInfo{SignalDBm: -80, LinkSpeedMbps: 72},
			GatewayRTT:       &diagnose.GatewayRTT{Sent: 5, Received: 5, LossPct: 0, AvgMs: 2},
			Wired100M:        true,
		},
		DNS:         &diagnose.DNSResult{Failed: 2, Slow: 3, Inconsistent: 1},
		Bufferbloat: &diagnose.BufferbloatResult{Grade: "severe", IdleAvgMs: 10, LoadedAvgMs: 130, DeltaMs: 120},
	}
	spd := &speed.Result{
		Latency: &speed.LatencyResult{Targets: []speed.LatencyTarget{
			{Kind: "gateway", Sent: 5, Received: 5, LossPct: 0, AvgMs: 2},
			{Kind: "public", Sent: 10, Received: 9, LossPct: 10, AvgMs: 300, P95Ms: 500, JitterMs: 80},
		}},
		Download: &speed.DownloadResult{
			Multi:  speed.ThroughputResult{Connections: 4, Mbps: 5},
			Single: &speed.ThroughputResult{Connections: 1, Mbps: 1},
		},
		Upload: &speed.UploadResult{ThroughputResult: speed.ThroughputResult{Mbps: 2}},
	}
	findings := []infer.Finding{
		{ID: "a", RuleID: "a", Severity: "critical"},
		{ID: "b", RuleID: "b", Severity: "warn"},
		{ID: "c", RuleID: "c", Severity: "info"},
	}
	s := ComputeSummary(diag, spd, findings)
	if s.Score < 0 || s.Score > 100 {
		t.Fatalf("score 越界: %d", s.Score)
	}
	if s.Score > 70 {
		t.Errorf("多项严重问题时总分应偏低，got %d", s.Score)
	}
	if s.Counts.Critical != 1 || s.Counts.Warn != 1 || s.Counts.Info != 1 {
		t.Errorf("counts = %+v", s.Counts)
	}
	for name, v := range map[string]int{
		"connectivity": s.SubScores.Connectivity,
		"dns":          s.SubScores.DNS,
		"latency":      s.SubScores.Latency,
		"download":     s.SubScores.Download,
		"upload":       s.SubScores.Upload,
		"bufferbloat":  s.SubScores.Bufferbloat,
	} {
		if v < 0 || v > 100 {
			t.Errorf("分项 %s 越界: %d", name, v)
		}
	}
	if s.SubScores.Bufferbloat != 30 {
		t.Errorf("severe bufferbloat 得分 = %d, want 30", s.SubScores.Bufferbloat)
	}
	if !strings.Contains(s.Grade, "（") {
		t.Errorf("grade = %q", s.Grade)
	}

	empty := ComputeSummary(nil, nil, nil)
	if empty.Score != 0 || !strings.Contains(empty.Grade, "D") {
		t.Errorf("空数据应为 0 分/D 级: %+v", empty)
	}
}

func TestBuildDefaults(t *testing.T) {
	r := Build(BuildInput{})
	if r.SchemaVersion != SchemaVersion {
		t.Errorf("schema = %d", r.SchemaVersion)
	}
	if r.ID == "" || r.ToolVersion == "" {
		t.Errorf("ID/版本不应为空: %+v", r)
	}
	if r.Findings == nil {
		t.Error("Findings 应为空切片而非 nil")
	}
	if r.Environment.OS == "" || r.Environment.Arch == "" {
		t.Errorf("环境信息缺失: %+v", r.Environment)
	}
	if r.Masked {
		t.Error("Build 默认不应标记已脱敏（由导出层决定）")
	}
}

func TestMaskSensitive(t *testing.T) {
	orig := Build(BuildInput{
		ID: "mask-test",
		Diagnosis: &diagnose.Result{
			Local: &diagnose.LocalResult{Interfaces: []sysinfo.InterfaceInfo{
				{Name: "eth0", HardwareAddr: "aa:bb:cc:dd:ee:ff"},
			}},
			Proxy: &diagnose.ProxyDetection{
				Env:        []sysinfo.EnvProxy{{Name: "HTTPS_PROXY", Value: "http://user:secret@127.0.0.1:8080"}},
				HTTPProxy:  "http://user:secret@127.0.0.1:8080",
				HTTPSProxy: "http://user:secret@127.0.0.1:8080",
				Source:     "test",
			},
			PublicInfo: &diagnose.PublicInfoResult{Enabled: true, IP: "203.0.113.5", Org: "AS123 ISP"},
			Checks: []diagnose.CheckResult{{
				ID: "public_info", Evidence: []string{"出口 IP: 203.0.113.5"}, Metrics: map[string]any{"ip": "203.0.113.5"},
			}},
		},
		Findings: []infer.Finding{{
			ID: "f1", RuleID: "f1", Severity: "info", Hypothesis: "test",
			Evidence: []infer.Evidence{{Label: "mac", Value: "aa:bb:cc:dd:ee:ff"}, {Label: "ip", Value: "203.0.113.5"}},
		}},
	})

	masked := Mask(orig)
	if !masked.Masked {
		t.Error("Mask 应标记 Masked=true")
	}
	if got := masked.Diagnosis.Local.Interfaces[0].HardwareAddr; got != "aa:bb:cc:**:**:**" {
		t.Errorf("MAC 脱敏结果 = %q", got)
	}
	if got := masked.Diagnosis.PublicInfo.IP; got != "203.0.*.*" {
		t.Errorf("公网 IP 脱敏结果 = %q", got)
	}
	if strings.Contains(masked.Diagnosis.Proxy.HTTPProxy, "secret") || strings.Contains(masked.Diagnosis.Proxy.Env[0].Value, "secret") {
		t.Errorf("代理凭据未脱敏: %+v / %+v", masked.Diagnosis.Proxy.HTTPProxy, masked.Diagnosis.Proxy.Env)
	}
	jsonBytes, _ := RenderJSON(masked)
	if strings.Contains(string(jsonBytes), "203.0.113.5") || strings.Contains(string(jsonBytes), "user:secret") {
		t.Errorf("脱敏后 JSON 仍含敏感信息:\n%s", jsonBytes)
	}
	if masked.Diagnosis.Checks[0].Metrics["ip"] != "203.0.*.*" {
		t.Errorf("check metrics IP 未脱敏: %v", masked.Diagnosis.Checks[0].Metrics)
	}
	// 原始报告不应被修改
	if orig.Diagnosis.PublicInfo.IP != "203.0.113.5" || orig.Diagnosis.Local.Interfaces[0].HardwareAddr != "aa:bb:cc:dd:ee:ff" {
		t.Error("Mask 不应修改原始报告")
	}
	unmasked := Unmasked(orig)
	if unmasked.Masked || unmasked.Diagnosis.PublicInfo.IP != "203.0.113.5" {
		t.Errorf("Unmasked 结果异常: masked=%v ip=%s", unmasked.Masked, unmasked.Diagnosis.PublicInfo.IP)
	}
}

func TestMaskHelpers(t *testing.T) {
	if got := MaskMAC("AA-BB-CC-DD-EE-FF"); got != "aa:bb:cc:**:**:**" {
		t.Errorf("MaskMAC = %q", got)
	}
	if got := MaskIP("203.0.113.5"); got != "203.0.*.*" {
		t.Errorf("MaskIP v4 = %q", got)
	}
	if got := MaskIP("2001:db8:85a3::8a2e:370:7334"); !strings.HasPrefix(got, "2001:db8:") {
		t.Errorf("MaskIP v6 = %q", got)
	}
	if got := MaskURL("http://u:p@proxy.local:8080"); strings.Contains(got, "u:p") {
		t.Errorf("MaskURL = %q", got)
	}
	if got := MaskURL("http://proxy.local:8080"); got != "http://proxy.local:8080" {
		t.Errorf("无凭据 URL 不应改变: %q", got)
	}
}

func TestRenderFormats(t *testing.T) {
	started := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	r := Build(BuildInput{
		ID:         "render-1",
		StartedAt:  started,
		FinishedAt: started.Add(30 * time.Second),
		Diagnosis: &diagnose.Result{
			Checks: []diagnose.CheckResult{{
				ID: "local_link", Title: "本机连接与网关", Status: "ok", Severity: "info",
				Evidence: []string{"主接口: eth0"}, Metrics: map[string]any{},
			}},
			Bufferbloat: &diagnose.BufferbloatResult{Grade: "good", IdleAvgMs: 10, LoadedAvgMs: 15, DeltaMs: 5, Node: "test"},
		},
		Speed: &speed.Result{
			Node: speed.Node{Name: "test-node"},
			Latency: &speed.LatencyResult{Targets: []speed.LatencyTarget{
				{Name: "公共节点", Kind: "public", Method: "http", Sent: 10, Received: 10, LossPct: 0, MinMs: 10, AvgMs: 20, P95Ms: 30, JitterMs: 2},
			}},
			Download: &speed.DownloadResult{
				Node: "test-node", ChunkBytes: 1024,
				Multi:  speed.ThroughputResult{Connections: 4, Mbps: 100, PeakMbps: 120, Bytes: 1 << 20},
				Single: &speed.ThroughputResult{Connections: 1, Mbps: 40, PeakMbps: 50, Bytes: 1 << 19},
			},
			Upload: &speed.UploadResult{Node: "test-node", ChunkBytes: 1024, ThroughputResult: speed.ThroughputResult{Connections: 4, Mbps: 50, PeakMbps: 60, Bytes: 1 << 19}},
		},
		Findings: []infer.Finding{{
			ID: "wifi_weak", RuleID: "wifi_weak", Category: "wifi", Severity: "warn", Confidence: "high",
			Hypothesis: "Wi-Fi 信号弱 <script>alert(1)</script>",
			Evidence:   []infer.Evidence{{Label: "信号", Value: "-80 dBm"}},
			Suggestion: infer.Suggestion{Steps: []string{"靠近路由器"}, Risk: "low", Commands: []string{"echo test"}},
		}},
	})

	jsonBytes, err := Render("json", r)
	if err != nil {
		t.Fatal(err)
	}
	var parsed Report
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		t.Fatalf("JSON 无效: %v", err)
	}
	if parsed.ID != "render-1" || len(parsed.Findings) != 1 {
		t.Errorf("JSON 内容异常: %+v", parsed)
	}

	md := RenderMarkdown(r)
	for _, want := range []string{"NetDoctor 网络体检报告", "分项得分", "推断结论", "Wi-Fi 信号弱", "延迟 / 抖动 / 丢包", "下载", "上传", "诊断明细", "只做只读诊断"} {
		if !strings.Contains(md, want) {
			t.Errorf("Markdown 缺少 %q", want)
		}
	}

	html := RenderHTML(r)
	for _, want := range []string{"NetDoctor 网络体检报告", "只做只读诊断", "分项得分", "推断结论", "Wi-Fi 信号弱", "test-node"} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML 缺少 %q", want)
		}
	}
	if strings.Contains(html, "<script>alert(1)</script>") {
		t.Error("HTML 未转义用户/推断内容")
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Error("HTML 应包含转义后的内容")
	}

	if _, err := Render("pdf", r); err == nil {
		t.Error("不支持的格式应返回错误")
	}
}
