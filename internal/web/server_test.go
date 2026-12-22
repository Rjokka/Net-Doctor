package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/check"
	"github.com/Rjokka/Net-Doctor/internal/config"
	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/report"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/store"
	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

func sampleReport(id string, started time.Time, score int, download float64) *report.Report {
	rep := report.Build(report.BuildInput{
		ID:         id,
		StartedAt:  started,
		FinishedAt: started.Add(5 * time.Second),
		Diagnosis: &diagnose.Result{
			Local: &diagnose.LocalResult{
				Interfaces: []sysinfo.InterfaceInfo{{Name: "eth0", HardwareAddr: "aa:bb:cc:dd:ee:ff"}},
			},
			PublicInfo: &diagnose.PublicInfoResult{Enabled: true, IP: "203.0.113.5"},
			Checks: []diagnose.CheckResult{{
				ID: "public_info", Title: "公网信息", Status: "ok", Severity: "info",
				Evidence: []string{"出口 IP: 203.0.113.5"}, Metrics: map[string]any{"ip": "203.0.113.5"},
			}},
			Bufferbloat: &diagnose.BufferbloatResult{Grade: "good", IdleAvgMs: 10, LoadedAvgMs: 12, DeltaMs: 2},
		},
		Speed: &speed.Result{
			Node: speed.Node{Name: "test-node"},
			Latency: &speed.LatencyResult{Targets: []speed.LatencyTarget{
				{Name: "公共节点", Kind: "public", Method: "http", Sent: 5, Received: 5, AvgMs: 20},
			}},
			Download: &speed.DownloadResult{Node: "test-node", Multi: speed.ThroughputResult{Connections: 4, Mbps: download, Bytes: 1 << 20}},
			Upload:   &speed.UploadResult{Node: "test-node", ThroughputResult: speed.ThroughputResult{Connections: 4, Mbps: 50, Bytes: 1 << 19}},
		},
		Findings: []infer.Finding{{ID: "proxy_vpn", RuleID: "proxy_vpn", Severity: "info", Hypothesis: "测试结论"}},
	})
	rep.Summary.Score = score
	return rep
}

func newTestServer(t *testing.T, runner func(context.Context, check.Options) (*report.Report, error)) (*Server, *store.Store, string) {
	t.Helper()
	st, err := store.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	settingsPath := filepath.Join(t.TempDir(), "web-settings.json")
	staticFS := fstest.MapFS{
		"index.html":    {Data: []byte("<html><body>NetDoctor SPA</body></html>")},
		"assets/app.js": {Data: []byte("console.log('netdoctor')")},
	}
	if runner == nil {
		runner = func(ctx context.Context, opts check.Options) (*report.Report, error) {
			if opts.Progress != nil {
				opts.Progress(check.ProgressEvent{Stage: "connectivity", Status: "start", Message: "开始"})
				opts.Progress(check.ProgressEvent{Stage: "connectivity", Status: "done", Message: "完成"})
				opts.Progress(check.ProgressEvent{Stage: "infer", Status: "start", Message: "推断"})
			}
			return sampleReport("test-report-1", time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), 88, 100), nil
		}
	}
	srv, err := New(Options{
		Config:       config.Default(),
		Store:        st,
		SettingsPath: settingsPath,
		StaticFS:     staticFS,
		CheckRunner:  runner,
	})
	if err != nil {
		t.Fatal(err)
	}
	return srv, st, settingsPath
}

func TestStaticAndVersion(t *testing.T) {
	srv, _, _ := newTestServer(t, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "NetDoctor SPA") {
		t.Errorf("index 响应异常: %d %s", resp.StatusCode, body)
	}

	// SPA 路由回退
	resp2, err := http.Get(ts.URL + "/result/abc")
	if err != nil {
		t.Fatal(err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if !strings.Contains(string(body2), "NetDoctor SPA") {
		t.Errorf("SPA 路由应回退 index.html: %s", body2)
	}

	resp3, err := http.Get(ts.URL + "/assets/app.js")
	if err != nil {
		t.Fatal(err)
	}
	body3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	if !strings.Contains(string(body3), "netdoctor") {
		t.Errorf("静态资源内容异常: %s", body3)
	}

	resp4, _ := http.Get(ts.URL + "/assets/missing.js")
	resp4.Body.Close()
	if resp4.StatusCode != 404 {
		t.Errorf("缺失静态资源应 404, got %d", resp4.StatusCode)
	}

	resp5, err := http.Get(ts.URL + "/api/version")
	if err != nil {
		t.Fatal(err)
	}
	var ver map[string]string
	_ = json.NewDecoder(resp5.Body).Decode(&ver)
	resp5.Body.Close()
	if resp5.StatusCode != 200 || ver["version"] == "" || ver["os"] == "" {
		t.Errorf("version API 异常: %d %v", resp5.StatusCode, ver)
	}
}

func TestSettingsAPI(t *testing.T) {
	srv, _, settingsPath := newTestServer(t, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/settings")
	if err != nil {
		t.Fatal(err)
	}
	var st Settings
	_ = json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if len(st.Nodes) == 0 || st.UploadEnabled || st.ShowSensitive {
		t.Errorf("默认设置异常: %+v", st)
	}

	newSettings := Settings{
		Nodes: []config.NodeConfig{{
			Name: "custom", LatencyURL: "http://127.0.0.1:1/lat",
			DownloadURL: "http://127.0.0.1:1/down?bytes={bytes}", UploadURL: "http://127.0.0.1:1/up",
		}},
		UploadEnabled: true,
		ShowSensitive: true,
	}
	payload, _ := json.Marshal(newSettings)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/settings", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	putResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	putResp.Body.Close()
	if putResp.StatusCode != 200 {
		t.Fatalf("PUT settings status = %d", putResp.StatusCode)
	}
	if _, err := os.Stat(settingsPath); err != nil {
		t.Errorf("设置文件未保存: %v", err)
	}
	got := srv.getSettings()
	if len(got.Nodes) != 1 || got.Nodes[0].Name != "custom" || !got.UploadEnabled || !got.ShowSensitive {
		t.Errorf("设置未生效: %+v", got)
	}

	bad, _ := json.Marshal(Settings{Nodes: []config.NodeConfig{{Name: "", DownloadURL: "ftp://x"}}})
	req2, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/settings", bytes.NewReader(bad))
	req2.Header.Set("Content-Type", "application/json")
	badResp, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatal(err)
	}
	badResp.Body.Close()
	if badResp.StatusCode != 400 {
		t.Errorf("非法设置应返回 400, got %d", badResp.StatusCode)
	}
}

func TestCheckSSEHistoryReportCompare(t *testing.T) {
	srv, st, _ := newTestServer(t, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/check", "application/json", strings.NewReader(`{"upload":true}`))
	if err != nil {
		t.Fatal(err)
	}
	var start struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&start)
	resp.Body.Close()
	if start.ID == "" {
		t.Fatal("POST /api/check 未返回 id")
	}

	// 读取 SSE 事件
	evResp, err := http.Get(ts.URL + "/api/check/" + start.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	evBody, _ := io.ReadAll(evResp.Body)
	evResp.Body.Close()
	if ct := evResp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Errorf("SSE Content-Type = %q", ct)
	}
	text := string(evBody)
	for _, want := range []string{"event: progress", "event: done", `"stage":"connectivity"`, `"test-report-1"`} {
		if !strings.Contains(text, want) {
			t.Errorf("SSE 缺少 %q:\n%s", want, text)
		}
	}

	// 历史列表
	histResp, err := http.Get(ts.URL + "/api/history")
	if err != nil {
		t.Fatal(err)
	}
	var hist struct {
		Items []store.Summary `json:"items"`
	}
	_ = json.NewDecoder(histResp.Body).Decode(&hist)
	histResp.Body.Close()
	if len(hist.Items) != 1 || hist.Items[0].ID != "test-report-1" {
		t.Fatalf("历史列表异常: %+v", hist.Items)
	}

	// 默认脱敏读取
	getResp, err := http.Get(ts.URL + "/api/history/test-report-1")
	if err != nil {
		t.Fatal(err)
	}
	var masked report.Report
	_ = json.NewDecoder(getResp.Body).Decode(&masked)
	getResp.Body.Close()
	if !masked.Masked {
		t.Error("默认应返回脱敏报告")
	}
	if masked.Diagnosis.PublicInfo.IP != "203.0.*.*" {
		t.Errorf("公网 IP 未脱敏: %s", masked.Diagnosis.PublicInfo.IP)
	}
	if masked.Diagnosis.Local.Interfaces[0].HardwareAddr != "aa:bb:cc:**:**:**" {
		t.Errorf("MAC 未脱敏: %s", masked.Diagnosis.Local.Interfaces[0].HardwareAddr)
	}

	// show_sensitive=1 覆盖
	rawResp, err := http.Get(ts.URL + "/api/history/test-report-1?show_sensitive=1")
	if err != nil {
		t.Fatal(err)
	}
	var raw report.Report
	_ = json.NewDecoder(rawResp.Body).Decode(&raw)
	rawResp.Body.Close()
	if raw.Masked || raw.Diagnosis.PublicInfo.IP != "203.0.113.5" {
		t.Errorf("show_sensitive=1 应返回原始信息: masked=%v ip=%s", raw.Masked, raw.Diagnosis.PublicInfo.IP)
	}

	// 报告导出
	repResp, err := http.Get(ts.URL + "/api/report/test-report-1?format=html")
	if err != nil {
		t.Fatal(err)
	}
	htmlBody, _ := io.ReadAll(repResp.Body)
	repResp.Body.Close()
	if repResp.StatusCode != 200 || !strings.Contains(string(htmlBody), "NetDoctor 网络体检报告") {
		t.Errorf("HTML 导出异常: %d", repResp.StatusCode)
	}
	if cd := repResp.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	badResp, _ := http.Get(ts.URL + "/api/report/test-report-1?format=pdf")
	badResp.Body.Close()
	if badResp.StatusCode != 400 {
		t.Errorf("非法格式应返回 400, got %d", badResp.StatusCode)
	}

	// 对比：再存一份
	second := sampleReport("test-report-2", time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC), 95, 200)
	if err := st.Save(second); err != nil {
		t.Fatal(err)
	}
	cmpResp, err := http.Get(ts.URL + "/api/compare?a=test-report-1&b=test-report-2")
	if err != nil {
		t.Fatal(err)
	}
	var cmp store.Comparison
	_ = json.NewDecoder(cmpResp.Body).Decode(&cmp)
	cmpResp.Body.Close()
	if cmpResp.StatusCode != 200 || cmp.ScoreDelta != 7 || cmp.DownloadMbps.Delta != 100 {
		t.Errorf("对比结果异常: status=%d cmp=%+v", cmpResp.StatusCode, cmp)
	}

	// latest 别名
	latestResp, err := http.Get(ts.URL + "/api/history/latest")
	if err != nil {
		t.Fatal(err)
	}
	var latest report.Report
	_ = json.NewDecoder(latestResp.Body).Decode(&latest)
	latestResp.Body.Close()
	if latest.ID != "test-report-2" {
		t.Errorf("latest = %q, want test-report-2", latest.ID)
	}
}

func TestCheckCancelAndNotFound(t *testing.T) {
	runner := func(ctx context.Context, opts check.Options) (*report.Report, error) {
		if opts.Progress != nil {
			opts.Progress(check.ProgressEvent{Stage: "latency", Status: "start", Message: "开始延迟"})
		}
		<-ctx.Done()
		rep := sampleReport("cancelled-1", time.Now(), 50, 10)
		rep.Cancelled = true
		return rep, ctx.Err()
	}
	srv, _, _ := newTestServer(t, runner)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/api/check", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var start struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&start)
	resp.Body.Close()

	cancelResp, err := http.Post(ts.URL+"/api/check/"+start.ID+"/cancel", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	cancelResp.Body.Close()
	if cancelResp.StatusCode != 200 {
		t.Fatalf("cancel status = %d", cancelResp.StatusCode)
	}

	evResp, err := http.Get(ts.URL + "/api/check/" + start.ID + "/events")
	if err != nil {
		t.Fatal(err)
	}
	evBody, _ := io.ReadAll(evResp.Body)
	evResp.Body.Close()
	if !strings.Contains(string(evBody), `"cancelled":true`) {
		t.Errorf("取消后 done 事件应标记 cancelled:\n%s", evBody)
	}

	nf, _ := http.Get(ts.URL + "/api/check/no-such-job/events")
	nf.Body.Close()
	if nf.StatusCode != 404 {
		t.Errorf("未知任务应 404, got %d", nf.StatusCode)
	}
}
