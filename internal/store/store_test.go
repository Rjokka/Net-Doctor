package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/infer"
	"github.com/Rjokka/Net-Doctor/internal/report"
	"github.com/Rjokka/Net-Doctor/internal/speed"
)

func sampleReport(id string, started time.Time, score int, download, upload, latency float64, rules ...string) *report.Report {
	findings := make([]infer.Finding, 0, len(rules))
	for _, rule := range rules {
		findings = append(findings, infer.Finding{ID: rule, RuleID: rule, Severity: "warn", Hypothesis: "测试结论 " + rule})
	}
	r := report.Build(report.BuildInput{
		ID:         id,
		StartedAt:  started,
		FinishedAt: started.Add(10 * time.Second),
		Speed: &speed.Result{
			Latency:  &speed.LatencyResult{Targets: []speed.LatencyTarget{{Kind: "public", AvgMs: latency}}},
			Download: &speed.DownloadResult{Multi: speed.ThroughputResult{Mbps: download}},
			Upload:   &speed.UploadResult{ThroughputResult: speed.ThroughputResult{Mbps: upload}},
		},
		Findings: findings,
	})
	r.Summary.Score = score
	return r
}

func TestSaveListGetDelete(t *testing.T) {
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	r1 := sampleReport("report-1", t1, 80, 100, 50, 20)
	r2 := sampleReport("report-2", t2, 90, 200, 80, 10)
	if err := st.Save(r1); err != nil {
		t.Fatal(err)
	}
	if err := st.Save(r2); err != nil {
		t.Fatal(err)
	}

	list, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("len(list) = %d, want 2", len(list))
	}
	if list[0].ID != "report-2" || list[1].ID != "report-1" {
		t.Errorf("应按开始时间倒序: %+v", list)
	}
	if list[0].DownloadMbps != 200 || list[0].Score != 90 {
		t.Errorf("摘要字段异常: %+v", list[0])
	}

	got, err := st.Get("report-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "report-1" || got.Summary.Score != 80 {
		t.Errorf("Get 结果异常: %+v", got)
	}

	if err := st.Delete("report-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get("report-1"); err == nil {
		t.Error("删除后 Get 应报错")
	}
	if err := st.Delete("missing"); err == nil {
		t.Error("删除不存在的报告应报错")
	}
}

func TestInvalidIDAndCorruptFile(t *testing.T) {
	st, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Get("../escape"); err == nil {
		t.Error("非法 ID 应被拒绝")
	}
	if err := st.Save(&report.Report{ID: "bad/id"}); err == nil {
		t.Error("非法 ID 保存应被拒绝")
	}
	if err := os.WriteFile(filepath.Join(st.Dir(), "corrupt.json"), []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := sampleReport("ok-1", time.Now(), 88, 10, 5, 20)
	if err := st.Save(r); err != nil {
		t.Fatal(err)
	}
	list, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "ok-1" {
		t.Errorf("损坏文件应被跳过: %+v", list)
	}
}

func TestCompare(t *testing.T) {
	t1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	from := sampleReport("a", t1, 70, 100, 20, 50, "dns_slow", "bufferbloat")
	to := sampleReport("b", t1.Add(time.Hour), 85, 150, 25, 30, "dns_slow", "high_connections")
	c := Compare(from, to)
	if c.FromID != "a" || c.ToID != "b" {
		t.Errorf("ID 异常: %+v", c)
	}
	if c.ScoreDelta != 15 {
		t.Errorf("ScoreDelta = %d, want 15", c.ScoreDelta)
	}
	if c.DownloadMbps.Delta != 50 || c.UploadMbps.Delta != 5 || c.PublicLatencyMs.Delta != -20 {
		t.Errorf("指标差值异常: down=%+v up=%+v lat=%+v", c.DownloadMbps, c.UploadMbps, c.PublicLatencyMs)
	}
	if len(c.NewFindings) != 1 || c.NewFindings[0] != "high_connections" {
		t.Errorf("NewFindings = %v", c.NewFindings)
	}
	if len(c.ResolvedFindings) != 1 || c.ResolvedFindings[0] != "bufferbloat" {
		t.Errorf("ResolvedFindings = %v", c.ResolvedFindings)
	}
	if len(c.PersistedFindings) != 1 || c.PersistedFindings[0] != "dns_slow" {
		t.Errorf("PersistedFindings = %v", c.PersistedFindings)
	}
	if !strings.Contains(c.Summary, "总分 +15") || !strings.Contains(c.Summary, "新增 1 项") {
		t.Errorf("Summary = %q", c.Summary)
	}
}
