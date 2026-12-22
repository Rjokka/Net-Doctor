package check

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/diagnose"
	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

type fakeProvider struct {
	netInfo sysinfo.NetworkInfo
}

func (f fakeProvider) Collect(ctx context.Context) sysinfo.NetworkInfo { return f.netInfo }
func (f fakeProvider) ProbeGateway(ctx context.Context, timeout time.Duration, count int) speed.LatencyTarget {
	return speed.LatencyTarget{Address: "192.168.1.1", Method: speed.MethodTCP, Sent: 3, Received: 3, AvgMs: 2}
}
func (f fakeProvider) TCPConnections(ctx context.Context, topN int) sysinfo.ConnectionsInfo {
	return sysinfo.ConnectionsInfo{Total: 20, States: map[string]int{"ESTABLISHED": 20}}
}
func (f fakeProvider) Traceroute(ctx context.Context, target string, maxHops int, timeout time.Duration) sysinfo.TracerouteResult {
	return sysinfo.TracerouteResult{Target: target, Hops: []sysinfo.TracerouteHop{{Hop: 1, Address: "192.168.1.1", RTTMs: []float64{2}}}}
}
func (f fakeProvider) ProxyProcesses(ctx context.Context) []string { return nil }
func (f fakeProvider) ListeningPorts(ctx context.Context, ports []int, timeout time.Duration) []int {
	return nil
}
func (f fakeProvider) LookupHost(ctx context.Context, resolverAddress, domain string) ([]string, error) {
	return []string{"93.184.216.34"}, nil
}

func newTestNode(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/lat", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.CopyN(w, zeroReader{}, 64*1024)
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) { return len(p), nil }

func testOptions(srv *httptest.Server) Options {
	node := speed.Node{Name: "local-test", LatencyURL: srv.URL + "/lat", DownloadURL: srv.URL + "/down?bytes={bytes}", UploadURL: srv.URL + "/up"}
	provider := fakeProvider{netInfo: sysinfo.NetworkInfo{
		Interfaces: []sysinfo.InterfaceInfo{{Name: "eth0", Type: "ethernet", Up: true, SpeedMbps: 1000, IPv4: []string{"192.168.1.10"}}},
		Gateway:    "192.168.1.1",
		DNS:        sysinfo.DNSInfo{Servers: []string{"192.168.1.1"}},
		Proxy:      sysinfo.ProxyInfo{Source: "test"},
	}}
	return Options{
		Diagnose: diagnose.Options{
			Provider: provider,
			Nodes:    []speed.Node{node},
			DNS: diagnose.DNSOptions{
				Timeout:         200 * time.Millisecond,
				SlowThreshold:   100 * time.Millisecond,
				DomesticDomains: []string{"example.com"},
				Resolvers:       []diagnose.ResolverOption{{Name: "test", Address: "127.0.0.1:1", Region: "domestic"}},
			},
			Proxy:       diagnose.ProxyOptions{CommonPorts: []int{}, PortProbeTimeout: 10 * time.Millisecond},
			Connections: diagnose.ConnectionsOptions{WarnThreshold: 500, CriticalThreshold: 1500, TopN: 3},
			Route:       diagnose.RouteOptions{MaxHops: 3, Timeout: time.Second, HopLatencyWarn: 150 * time.Millisecond, Target: "127.0.0.1"},
			Bufferbloat: diagnose.BufferbloatOptions{IdleProbes: 2, LoadProbes: 2, LoadDuration: 300 * time.Millisecond, Connections: 1, ModerateDeltaMs: 30, SevereDeltaMs: 100, ChunkBytes: 64 * 1024, ProbeTimeout: 500 * time.Millisecond},
			HTTPClient:  srv.Client(),
			WiFi:        diagnose.WiFiThresholds{WeakSignalDBm: -75, FairSignalDBm: -65},
			Wired:       diagnose.WiredThresholds{SlowLinkMbps: 100},
		},
		Speed: speed.Options{
			Duration: 150 * time.Millisecond, Warmup: 50 * time.Millisecond, Connections: 2,
			SingleCompare: true, Download: true, Upload: true,
			ChunkBytes: 64 * 1024, UploadChunkBytes: 64 * 1024, SampleInterval: 50 * time.Millisecond,
			NodeSelectTimeout: time.Second, UseEnvProxy: false, Nodes: []speed.Node{node},
			Latency: speed.LatencyOptions{Count: 2, Interval: 5 * time.Millisecond, Timeout: 500 * time.Millisecond, MaxConsecutiveFailures: 2, IncludeGateway: false},
		},
	}
}

func TestRunFullCheck(t *testing.T) {
	srv := newTestNode(t)
	opts := testOptions(srv)
	var progress []ProgressEvent
	opts.Progress = func(ev ProgressEvent) { progress = append(progress, ev) }

	rep, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if rep == nil || rep.ID == "" {
		t.Fatalf("报告异常: %+v", rep)
	}
	if rep.Cancelled {
		t.Error("不应标记为取消")
	}
	if len(rep.Failures) != 0 {
		t.Errorf("不应有失败项: %v", rep.Failures)
	}
	if rep.Speed == nil || rep.Speed.Download == nil || rep.Speed.Download.Multi.Bytes <= 0 {
		t.Errorf("测速结果异常: %+v", rep.Speed)
	}
	if rep.Diagnosis == nil || rep.Diagnosis.Bufferbloat == nil || rep.Diagnosis.Bufferbloat.Grade == "unknown" {
		t.Errorf("Bufferbloat 结果异常: %+v", rep.Diagnosis)
	}
	foundBB := false
	for _, c := range rep.Diagnosis.Checks {
		if c.ID == "bufferbloat" {
			foundBB = true
		}
	}
	if !foundBB {
		t.Error("诊断检查项应包含 bufferbloat")
	}
	if rep.Summary.Score < 0 || rep.Summary.Score > 100 {
		t.Errorf("总分越界: %d", rep.Summary.Score)
	}
	if rep.Summary.SubScores.Download <= 0 {
		t.Errorf("下载分项得分异常: %+v", rep.Summary.SubScores)
	}
	if rep.Findings == nil {
		t.Error("Findings 应为空切片而非 nil")
	}

	stages := map[string]bool{}
	for _, ev := range progress {
		stages[ev.Stage] = true
	}
	for _, want := range []string{"connectivity", "dns", "proxy", "latency", "download", "upload", "bufferbloat", "infer", "done"} {
		if !stages[want] {
			t.Errorf("缺少进度阶段 %q，已有: %v", want, stages)
		}
	}
}

func TestRunCheckCanceled(t *testing.T) {
	srv := newTestNode(t)
	opts := testOptions(srv)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rep, err := Run(ctx, opts)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if rep == nil || !rep.Cancelled {
		t.Fatalf("应返回 Cancelled 报告: %+v", rep)
	}
}
