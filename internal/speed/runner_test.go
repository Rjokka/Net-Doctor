package speed

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNodeServer 模拟测速节点的延迟、下载、上传端点。
type fakeNodeServer struct {
	*httptest.Server
	mu           sync.Mutex
	downloadFail bool
	uploadFail   bool
	streamDown   bool
	downloadHits int
	uploadHits   int
}

func newFakeNodeServer(t *testing.T) *fakeNodeServer {
	t.Helper()
	f := &fakeNodeServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/lat", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.downloadHits++
		fail := f.downloadFail
		stream := f.streamDown
		f.mu.Unlock()
		if fail {
			http.Error(w, "download failed", http.StatusInternalServerError)
			return
		}
		n := 64 * 1024
		if raw := r.URL.Query().Get("bytes"); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 1<<20 {
				n = parsed
			}
		}
		if stream {
			for {
				if _, err := w.Write(make([]byte, 16*1024)); err != nil {
					return
				}
				select {
				case <-r.Context().Done():
					return
				default:
				}
			}
		}
		_, _ = io.CopyN(w, zeroReader{}, int64(n))
	})
	mux.HandleFunc("/up", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.uploadHits++
		fail := f.uploadFail
		f.mu.Unlock()
		_, _ = io.Copy(io.Discard, r.Body)
		if fail {
			http.Error(w, "upload failed", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Server.Close)
	return f
}

func (f *fakeNodeServer) node(name string) Node {
	return Node{
		Name:        name,
		LatencyURL:  f.URL + "/lat",
		DownloadURL: f.URL + "/down?bytes={bytes}",
		UploadURL:   f.URL + "/up",
	}
}

func baseOptions(nodes ...Node) Options {
	return Options{
		Duration:          150 * time.Millisecond,
		Warmup:            50 * time.Millisecond,
		Connections:       2,
		SingleCompare:     true,
		Download:          true,
		Upload:            false,
		ChunkBytes:        64 * 1024,
		UploadChunkBytes:  64 * 1024,
		SampleInterval:    50 * time.Millisecond,
		NodeSelectTimeout: time.Second,
		UseEnvProxy:       false,
		Nodes:             nodes,
		Latency: LatencyOptions{
			Count:                  3,
			Interval:               5 * time.Millisecond,
			Timeout:                500 * time.Millisecond,
			MaxConsecutiveFailures: 2,
			IncludeGateway:         false,
		},
		ToolVersion: "test",
		UserAgent:   "NetDoctor/test",
	}
}

func TestRunFullFlowWithNodeSelectFallback(t *testing.T) {
	dead := newFakeNodeServer(t)
	deadURL := dead.URL
	dead.Server.Close() // 主节点不可达
	backup := newFakeNodeServer(t)

	opts := baseOptions(
		Node{Name: "primary", LatencyURL: deadURL + "/lat", DownloadURL: deadURL + "/down?bytes={bytes}", UploadURL: deadURL + "/up"},
		backup.node("backup"),
	)
	opts.Upload = true
	opts.Latency.CustomTargets = []CustomTarget{{Name: "自定义延迟", URL: backup.URL + "/lat"}}

	var mu sync.Mutex
	var events []ProgressEvent
	opts.Progress = func(ev ProgressEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Cancelled {
		t.Error("不应标记为已取消")
	}
	if len(res.Failures) != 0 {
		t.Errorf("不应有失败项: %v", res.Failures)
	}
	if res.Node.Name != "backup" {
		t.Errorf("最终节点 = %q, want backup", res.Node.Name)
	}
	if len(res.NodeFallbacks) != 1 {
		t.Fatalf("len(NodeFallbacks) = %d, want 1: %+v", len(res.NodeFallbacks), res.NodeFallbacks)
	}
	fb := res.NodeFallbacks[0]
	if fb.From != "primary" || fb.To != "backup" || fb.Phase != "node_select" || fb.Reason == "" {
		t.Errorf("回退事件异常: %+v", fb)
	}
	if len(res.Warnings) == 0 {
		t.Error("节点回退应产生警告")
	}
	if res.TotalDurationSeconds <= 0 {
		t.Errorf("TotalDurationSeconds = %v, want > 0", res.TotalDurationSeconds)
	}
	if res.StartedAt.IsZero() || res.FinishedAt.IsZero() {
		t.Error("开始/结束时间不应为零值")
	}

	if res.Latency == nil || len(res.Latency.Targets) != 2 {
		t.Fatalf("延迟结果异常: %+v", res.Latency)
	}
	if res.Latency.Node != "backup" {
		t.Errorf("Latency.Node = %q, want backup", res.Latency.Node)
	}
	pub := res.Latency.Targets[0]
	if pub.Kind != "public" || pub.Received != 3 || pub.LossPct != 0 {
		t.Errorf("公共节点延迟异常: %+v", pub)
	}
	custom := res.Latency.Targets[1]
	if custom.Name != "自定义延迟" || custom.Method != MethodHTTP || custom.Received != 3 {
		t.Errorf("自定义目标延迟异常: %+v", custom)
	}

	if res.Download == nil {
		t.Fatal("Download 结果为空")
	}
	dl := res.Download
	if dl.Node != "backup" || dl.Multi.Connections != 2 || dl.Multi.Bytes <= 0 || dl.Multi.Mbps <= 0 {
		t.Errorf("下载多连接结果异常: %+v", dl.Multi)
	}
	if dl.Single == nil || dl.Single.Connections != 1 || dl.Single.Bytes <= 0 {
		t.Errorf("下载单连接对比结果异常: %+v", dl.Single)
	}
	if dl.SingleToMultiRatio == nil {
		t.Error("应计算单连接/多连接比值")
	}
	if len(dl.Multi.Samples) == 0 {
		t.Error("下载结果应包含曲线采样点")
	}

	if res.Upload == nil {
		t.Fatal("Upload 结果为空")
	}
	up := res.Upload
	if up.Node != "backup" || up.Connections != 2 || up.Bytes <= 0 || up.Mbps <= 0 {
		t.Errorf("上传结果异常: %+v", up)
	}
	if len(up.Samples) == 0 {
		t.Error("上传结果应包含曲线采样点")
	}

	mu.Lock()
	defer mu.Unlock()
	phases := map[string]bool{}
	for _, ev := range events {
		phases[ev.Phase] = true
	}
	for _, want := range []string{"node", "latency", "download", "upload", "done"} {
		if !phases[want] {
			t.Errorf("缺少阶段进度事件 %q，已有: %v", want, phases)
		}
	}
}

func TestRunAllNodesUnreachable(t *testing.T) {
	dead := newFakeNodeServer(t)
	deadURL := dead.URL
	dead.Server.Close()

	opts := baseOptions(
		Node{Name: "a", LatencyURL: deadURL + "/lat", DownloadURL: deadURL + "/down?bytes={bytes}"},
		Node{Name: "b", LatencyURL: deadURL + "/lat"},
	)
	opts.NodeSelectTimeout = 300 * time.Millisecond
	opts.Latency.Count = 1

	res, err := Run(context.Background(), opts)
	if err == nil {
		t.Fatal("所有节点不可达应返回错误")
	}
	if !strings.Contains(err.Error(), "所有测速节点均不可达") {
		t.Errorf("错误信息应明确说明节点不可达: %v", err)
	}
	if res == nil {
		t.Fatal("失败时也应返回包含失败原因的结果")
	}
	if len(res.Failures) == 0 || !strings.Contains(strings.Join(res.Failures, " "), "所有测速节点均不可达") {
		t.Errorf("Failures 应记录节点不可达: %v", res.Failures)
	}
	if res.Download != nil || res.Upload != nil || res.Latency != nil {
		t.Errorf("节点不可达时不应产生测速数据: %+v", res)
	}
	if res.Node.Name != "" {
		t.Errorf("未选中节点时 Node.Name 应为空，got %q", res.Node.Name)
	}
}

func TestRunDownloadFallbackToBackup(t *testing.T) {
	primary := newFakeNodeServer(t)
	primary.mu.Lock()
	primary.downloadFail = true
	primary.mu.Unlock()
	backup := newFakeNodeServer(t)

	opts := baseOptions(primary.node("primary"), backup.node("backup"))
	opts.Upload = true

	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(res.Failures) != 0 {
		t.Errorf("不应有失败项: %v", res.Failures)
	}
	if res.Download == nil || res.Download.Node != "backup" {
		t.Fatalf("下载应回退到 backup: %+v", res.Download)
	}
	if len(res.NodeFallbacks) != 1 || res.NodeFallbacks[0].Phase != "download" {
		t.Errorf("应记录 download 阶段回退: %+v", res.NodeFallbacks)
	}
	if res.Node.Name != "backup" {
		t.Errorf("Node.Name = %q, want backup", res.Node.Name)
	}
	// 延迟阶段在主节点上完成。
	if res.Latency == nil || res.Latency.Node != "primary" {
		t.Errorf("延迟结果应来自 primary: %+v", res.Latency)
	}
	if res.Upload == nil || res.Upload.Node != "backup" {
		t.Errorf("上传应使用切换后的 backup 节点: %+v", res.Upload)
	}
}

func TestRunUploadOnlyNodePassesHealthCheck(t *testing.T) {
	node := newFakeNodeServer(t)
	opts := baseOptions(Node{Name: "upload-only", UploadURL: node.URL + "/up"})
	opts.Download = false
	opts.Upload = true

	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Node.Name != "upload-only" {
		t.Errorf("node = %q, want upload-only", res.Node.Name)
	}
	if len(res.Failures) != 0 {
		t.Errorf("不应有失败项: %v", res.Failures)
	}
	if res.Upload == nil || res.Upload.Node != "upload-only" || res.Upload.Bytes <= 0 {
		t.Fatalf("上传结果异常: %+v", res.Upload)
	}
}

func TestRunDownloadOnlyNodeDerivesPublicLatencyURL(t *testing.T) {
	node := newFakeNodeServer(t)
	opts := baseOptions(Node{Name: "download-only", DownloadURL: node.URL + "/down?bytes={bytes}"})
	opts.SingleCompare = false

	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Latency == nil || len(res.Latency.Targets) != 1 {
		t.Fatalf("应包含公共节点延迟目标: %+v", res.Latency)
	}
	target := res.Latency.Targets[0]
	if target.Kind != "public" || target.Address != node.URL+"/down?bytes=0" {
		t.Errorf("公共节点延迟目标异常: %+v", target)
	}
	if target.Received != 3 || target.LossPct != 0 {
		t.Errorf("公共节点延迟探测应成功: %+v", target)
	}
}

func TestRunUploadFallbackToBackup(t *testing.T) {
	primary := newFakeNodeServer(t)
	primary.mu.Lock()
	primary.uploadFail = true
	primary.mu.Unlock()
	backup := newFakeNodeServer(t)

	opts := baseOptions(primary.node("primary"), backup.node("backup"))
	opts.Upload = true

	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Download == nil || res.Download.Node != "primary" {
		t.Fatalf("下载应在 primary 上成功: %+v", res.Download)
	}
	if res.Upload == nil || res.Upload.Node != "backup" {
		t.Fatalf("上传应回退到 backup: %+v", res.Upload)
	}
	if len(res.NodeFallbacks) != 1 || res.NodeFallbacks[0].Phase != "upload" || res.NodeFallbacks[0].From != "primary" || res.NodeFallbacks[0].To != "backup" {
		t.Errorf("应记录 upload 阶段回退: %+v", res.NodeFallbacks)
	}
	if len(res.Failures) != 0 {
		t.Errorf("不应有失败项: %v", res.Failures)
	}
}

func TestRunUploadUnsupportedOnBackupNode(t *testing.T) {
	dead := newFakeNodeServer(t)
	deadURL := dead.URL
	dead.Server.Close()
	backup := newFakeNodeServer(t)
	backupNode := backup.node("backup")
	backupNode.UploadURL = "" // 备选节点不支持上传

	opts := baseOptions(
		Node{Name: "primary", LatencyURL: deadURL + "/lat", DownloadURL: deadURL + "/down?bytes={bytes}"},
		backupNode,
	)
	opts.Upload = true

	res, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if res.Download == nil || res.Download.Node != "backup" {
		t.Fatalf("下载应在 backup 上成功: %+v", res.Download)
	}
	if res.Upload != nil {
		t.Errorf("备选节点不支持上传时不应产生上传结果: %+v", res.Upload)
	}
	if len(res.Failures) == 0 || !strings.Contains(strings.Join(res.Failures, " "), "上传测速失败") {
		t.Errorf("应记录上传失败原因: %v", res.Failures)
	}
}

func TestRunCancellation(t *testing.T) {
	node := newFakeNodeServer(t)
	node.mu.Lock()
	node.streamDown = true
	node.mu.Unlock()

	opts := baseOptions(node.node("streaming"))
	opts.Duration = 5 * time.Second
	opts.Warmup = 50 * time.Millisecond
	opts.SingleCompare = false
	opts.Latency.Count = 1

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(250 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	res, err := Run(ctx, opts)
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("取消后应立即返回，耗时 %s", elapsed)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if res == nil || !res.Cancelled {
		t.Fatalf("结果应标记 Cancelled: %+v", res)
	}
	if res.FinishedAt.IsZero() {
		t.Error("取消时也应写入 FinishedAt")
	}
}

func TestRunValidation(t *testing.T) {
	valid := baseOptions(Node{Name: "n", LatencyURL: "http://127.0.0.1:1/lat"})
	tests := []struct {
		name    string
		mutate  func(o *Options)
		wantSub string
	}{
		{"duration 为 0", func(o *Options) { o.Duration = 0 }, "duration"},
		{"warmup 为负", func(o *Options) { o.Warmup = -time.Second }, "warmup"},
		{"warmup >= duration", func(o *Options) { o.Warmup = o.Duration }, "warmup"},
		{"connections 为 0", func(o *Options) { o.Connections = 0 }, "connections"},
		{"connections 过大", func(o *Options) { o.Connections = 100 }, "connections"},
		{"chunk 过小", func(o *Options) { o.ChunkBytes = 1 }, "chunk_bytes"},
		{"upload chunk 过小", func(o *Options) { o.UploadChunkBytes = 1 }, "upload_chunk_bytes"},
		{"sample interval 为 0", func(o *Options) { o.SampleInterval = 0 }, "sample_interval"},
		{"node select timeout 为 0", func(o *Options) { o.NodeSelectTimeout = 0 }, "node_select_timeout"},
		{"无节点", func(o *Options) { o.Nodes = nil }, "至少需要一个测速节点"},
		{"节点名为空", func(o *Options) { o.Nodes[0].Name = "" }, "name 不能为空"},
		{"节点无 URL", func(o *Options) { o.Nodes[0] = Node{Name: "empty"} }, "至少需要配置一个 URL"},
		{"latency count 为 0", func(o *Options) { o.Latency.Count = 0 }, "latency.count"},
		{"latency interval 为负", func(o *Options) { o.Latency.Interval = -time.Millisecond }, "latency.interval"},
		{"latency timeout 为 0", func(o *Options) { o.Latency.Timeout = 0 }, "latency.timeout"},
		{"连续失败为负", func(o *Options) { o.Latency.MaxConsecutiveFailures = -1 }, "max_consecutive_failures"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opts := valid
			opts.Nodes = append([]Node(nil), valid.Nodes...)
			tc.mutate(&opts)
			_, err := Run(context.Background(), opts)
			if err == nil {
				t.Fatal("期望校验失败")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("错误信息 %q 应包含 %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestEnvProxyConfigured(t *testing.T) {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		t.Setenv(name, "")
	}
	if name, ok := envProxyConfigured(); ok || name != "" {
		t.Errorf("清空代理变量后应返回 false，got %q, %v", name, ok)
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:18080")
	if name, ok := envProxyConfigured(); !ok || name != "HTTPS_PROXY" {
		t.Errorf("应检测到 HTTPS_PROXY，got %q, %v", name, ok)
	}
}
