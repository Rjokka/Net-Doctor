package speed

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	rtt, err := probeHTTP(context.Background(), srv.Client(), srv.URL, time.Second, "NetDoctor/test")
	if err != nil {
		t.Fatalf("probeHTTP() error = %v", err)
	}
	if rtt < 0 {
		t.Errorf("rtt = %s, want >= 0", rtt)
	}
}

func TestProbeHTTPTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	start := time.Now()
	_, err := probeHTTP(context.Background(), srv.Client(), srv.URL, 30*time.Millisecond, "")
	if err == nil {
		t.Fatal("期望超时错误，但请求成功")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("超时未生效，耗时 %s", elapsed)
	}
}

func TestProbeHTTPDoesNotBlockOnStalledBody(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	start := time.Now()
	rtt, err := probeHTTP(context.Background(), srv.Client(), srv.URL, 2*time.Second, "")
	if err != nil {
		t.Fatalf("probeHTTP() error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("响应体停滞不应阻塞探测，耗时 %s", elapsed)
	}
	if rtt < 0 {
		t.Errorf("rtt = %s, want >= 0", rtt)
	}
}

func TestProbeHTTPContextCancel(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(30 * time.Millisecond)
		cancel()
	}()
	_, err := probeHTTP(ctx, srv.Client(), srv.URL, 5*time.Second, "")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("取消后应返回 context.Canceled，got %v", err)
	}
}

func TestProbeTCPSuccessAndRefused(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	defer ln.Close()

	rtt, err := probeTCP(context.Background(), addr, time.Second)
	if err != nil {
		t.Fatalf("连接监听端口应成功: %v", err)
	}
	// Windows 时钟粒度较粗，本地回环连接可能测得 0；允许非负值。
	if rtt < 0 {
		t.Errorf("rtt = %s, want >= 0", rtt)
	}

	// 关闭监听后端口会返回 RST（connection refused），同样代表主机可达，应计为成功。
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closedLn.Addr().String()
	_ = closedLn.Close()

	rtt, err = probeTCP(context.Background(), closedAddr, time.Second)
	if err != nil {
		t.Fatalf("连接被拒绝应视为可达: %v", err)
	}
	if rtt < 0 {
		t.Errorf("rtt = %s, want >= 0", rtt)
	}
}

func TestMeasureLatencyTargetsAndMethods(t *testing.T) {
	var icmpCalls atomic.Int32
	probers := &proberFuncs{
		gateway: func(ctx context.Context) string { return "192.168.1.1" },
		icmp: func(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
			icmpCalls.Add(1)
			if host == "192.168.1.1" {
				return 5 * time.Millisecond, nil
			}
			return 0, errICMPUnavailable
		},
		http: func(ctx context.Context, rawURL string, timeout time.Duration) (time.Duration, error) {
			return 10 * time.Millisecond, nil
		},
		tcp: func(ctx context.Context, addr string, timeout time.Duration) (time.Duration, error) {
			return 20 * time.Millisecond, nil
		},
	}
	opts := LatencyOptions{
		Count:                  4,
		Interval:               time.Millisecond,
		Timeout:                100 * time.Millisecond,
		MaxConsecutiveFailures: 2,
		IncludeGateway:         true,
		CustomTargets: []CustomTarget{
			{Name: "自定义 TCP", URL: "tcp://1.1.1.1:443"},
			{Name: "自定义 HTTP", URL: "https://example.com/"},
			{Name: "自定义 ICMP", URL: "icmp://1.1.1.1"},
			{Name: "非法协议", URL: "udp://1.1.1.1:53"},
		},
	}

	var events []ProgressEvent
	res := measureLatency(context.Background(), opts, "https://speed.example/lat", "testnode", probers, func(ev ProgressEvent) {
		events = append(events, ev)
	})

	if res.Node != "testnode" {
		t.Errorf("Node = %q, want testnode", res.Node)
	}
	if res.Note == "" {
		t.Error("Note 不应为空")
	}
	if len(res.Targets) != 6 {
		t.Fatalf("len(Targets) = %d, want 6: %+v", len(res.Targets), res.Targets)
	}
	if len(events) != len(res.Targets) {
		t.Errorf("进度事件数 = %d, want %d", len(events), len(res.Targets))
	}

	byName := map[string]LatencyTarget{}
	for _, target := range res.Targets {
		byName[target.Name] = target
	}

	gw := byName["网关"]
	if gw.Method != MethodICMP || gw.Sent != 4 || gw.Received != 4 || gw.AvgMs != 5 || gw.LossPct != 0 {
		t.Errorf("网关结果异常: %+v", gw)
	}
	pub := byName["公共节点 (testnode)"]
	if pub.Method != MethodHTTP || pub.Kind != "public" || pub.Sent != 4 || pub.AvgMs != 10 || !strings.Contains(pub.Note, "HTTP") {
		t.Errorf("公共节点结果异常: %+v", pub)
	}
	tcpTarget := byName["自定义 TCP"]
	if tcpTarget.Method != MethodTCP || tcpTarget.Address != "1.1.1.1:443" || tcpTarget.AvgMs != 20 {
		t.Errorf("自定义 TCP 结果异常: %+v", tcpTarget)
	}
	httpTarget := byName["自定义 HTTP"]
	if httpTarget.Method != MethodHTTP || httpTarget.AvgMs != 10 {
		t.Errorf("自定义 HTTP 结果异常: %+v", httpTarget)
	}
	icmpTarget := byName["自定义 ICMP"]
	if icmpTarget.Method != MethodICMP || icmpTarget.Sent != 1 || icmpTarget.Received != 0 || !icmpTarget.Aborted || !strings.Contains(icmpTarget.Error, "ICMP") {
		t.Errorf("自定义 ICMP 不可用时应立即中止并说明原因: %+v", icmpTarget)
	}
	badTarget := byName["非法协议"]
	if badTarget.Sent != 0 || !strings.Contains(badTarget.Error, "不支持的探测协议") {
		t.Errorf("非法协议应跳过并报错: %+v", badTarget)
	}
	// 网关 4 次 + 自定义 ICMP 1 次
	if got := icmpCalls.Load(); got != 5 {
		t.Errorf("icmp 调用次数 = %d, want 5", got)
	}
}

func TestMeasureLatencyLossJitterAndP95(t *testing.T) {
	var calls atomic.Int32
	probers := &proberFuncs{
		http: func(ctx context.Context, rawURL string, timeout time.Duration) (time.Duration, error) {
			n := calls.Add(1)
			switch n {
			case 1:
				return 10 * time.Millisecond, nil
			case 2:
				return 0, errors.New("模拟丢包")
			case 3:
				return 20 * time.Millisecond, nil
			case 4:
				return 0, errors.New("模拟丢包")
			default:
				return 30 * time.Millisecond, nil
			}
		},
	}
	opts := LatencyOptions{
		Count:                  5,
		Interval:               time.Millisecond,
		Timeout:                100 * time.Millisecond,
		MaxConsecutiveFailures: 3,
	}
	res := measureLatency(context.Background(), opts, "https://example.test/lat", "node", probers, nil)
	if len(res.Targets) != 1 {
		t.Fatalf("len(Targets) = %d, want 1", len(res.Targets))
	}
	got := res.Targets[0]
	if got.Sent != 5 || got.Received != 3 {
		t.Errorf("Sent/Received = %d/%d, want 5/3", got.Sent, got.Received)
	}
	if got.LossPct != 40 {
		t.Errorf("LossPct = %v, want 40", got.LossPct)
	}
	if got.MinMs != 10 || got.AvgMs != 20 || got.P95Ms != 30 || got.JitterMs != 10 {
		t.Errorf("统计值异常: min=%v avg=%v p95=%v jitter=%v, want 10/20/30/10", got.MinMs, got.AvgMs, got.P95Ms, got.JitterMs)
	}
	if got.Aborted {
		t.Error("未达到连续失败阈值，不应中止")
	}
	if got.Error != "" {
		t.Errorf("有成功样本时不应设置 Error，got %q", got.Error)
	}
}

func TestMeasureLatencyAbortsAfterConsecutiveFailures(t *testing.T) {
	var calls atomic.Int32
	probers := &proberFuncs{
		http: func(ctx context.Context, rawURL string, timeout time.Duration) (time.Duration, error) {
			calls.Add(1)
			return 0, errors.New("网络不可达")
		},
	}
	opts := LatencyOptions{
		Count:                  10,
		Interval:               time.Millisecond,
		Timeout:                100 * time.Millisecond,
		MaxConsecutiveFailures: 3,
	}
	res := measureLatency(context.Background(), opts, "https://example.test/lat", "node", probers, nil)
	got := res.Targets[0]
	if got.Sent != 3 || got.Received != 0 || !got.Aborted {
		t.Errorf("应在连续 3 次失败后中止: %+v", got)
	}
	if got.LossPct != 100 {
		t.Errorf("LossPct = %v, want 100", got.LossPct)
	}
	if !strings.Contains(got.Error, "网络不可达") {
		t.Errorf("Error = %q，应包含失败原因", got.Error)
	}
	if calls.Load() != 3 {
		t.Errorf("探测次数 = %d, want 3", calls.Load())
	}
}

func TestMeasureGatewayFallbackToTCP(t *testing.T) {
	var tcpAddrs []string
	probers := &proberFuncs{
		gateway: func(ctx context.Context) string { return "10.0.0.1" },
		icmp: func(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
			return 0, fmt.Errorf("%w: permission denied", errICMPUnavailable)
		},
		tcp: func(ctx context.Context, addr string, timeout time.Duration) (time.Duration, error) {
			tcpAddrs = append(tcpAddrs, addr)
			if strings.HasSuffix(addr, ":80") {
				return 3 * time.Millisecond, nil
			}
			return 0, errors.New("timeout")
		},
	}
	opts := LatencyOptions{Count: 3, Interval: time.Millisecond, Timeout: 100 * time.Millisecond, MaxConsecutiveFailures: 2, IncludeGateway: true}
	res := measureLatency(context.Background(), opts, "", "node", probers, nil)
	if len(res.Targets) != 1 {
		t.Fatalf("len(Targets) = %d, want 1", len(res.Targets))
	}
	gw := res.Targets[0]
	if gw.Method != MethodTCP || gw.Address != "10.0.0.1:80" {
		t.Errorf("应回退到 TCP 80 端口: %+v", gw)
	}
	if gw.Sent != 3 || gw.Received != 3 || gw.AvgMs != 3 {
		t.Errorf("网关 TCP 统计异常: %+v", gw)
	}
	if !strings.Contains(gw.Note, "端口 80") || !strings.Contains(gw.Note, "ICMP") {
		t.Errorf("Note 应说明端口与 ICMP 情况: %q", gw.Note)
	}
	// 探测 53 失败 + 探测 80 成功 + 剩余 2 次 80
	if len(tcpAddrs) != 4 {
		t.Errorf("tcp 调用次数 = %d, want 4 (%v)", len(tcpAddrs), tcpAddrs)
	}
}

func TestMeasureGatewayICMPTimeoutFallsBackToTCP(t *testing.T) {
	probers := &proberFuncs{
		gateway: func(ctx context.Context) string { return "10.0.0.1" },
		icmp: func(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
			return 0, context.DeadlineExceeded
		},
		tcp: func(ctx context.Context, addr string, timeout time.Duration) (time.Duration, error) {
			if strings.HasSuffix(addr, ":443") {
				return 4 * time.Millisecond, nil
			}
			return 0, errors.New("refused? no, timeout")
		},
	}
	opts := LatencyOptions{Count: 2, Interval: time.Millisecond, Timeout: 100 * time.Millisecond, IncludeGateway: true}
	res := measureLatency(context.Background(), opts, "", "node", probers, nil)
	gw := res.Targets[0]
	if gw.Method != MethodTCP || gw.Address != "10.0.0.1:443" {
		t.Errorf("ICMP 超时后应尝试 TCP: %+v", gw)
	}
	if !strings.Contains(gw.Note, "超时") {
		t.Errorf("Note 应说明 ICMP 超时: %q", gw.Note)
	}
}

func TestMeasureGatewayUnreachable(t *testing.T) {
	var tcpCalls int
	probers := &proberFuncs{
		gateway: func(ctx context.Context) string { return "10.0.0.1" },
		icmp: func(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
			return 0, errICMPUnavailable
		},
		tcp: func(ctx context.Context, addr string, timeout time.Duration) (time.Duration, error) {
			tcpCalls++
			return 0, context.DeadlineExceeded
		},
	}
	opts := LatencyOptions{Count: 5, Interval: time.Millisecond, Timeout: 100 * time.Millisecond, IncludeGateway: true}
	res := measureLatency(context.Background(), opts, "", "node", probers, nil)
	gw := res.Targets[0]
	if gw.Sent != 1 || gw.Received != 0 || gw.LossPct != 100 || !gw.Aborted {
		t.Errorf("网关不可达结果异常: %+v", gw)
	}
	if !strings.Contains(gw.Error, "网关无响应") {
		t.Errorf("Error = %q，应说明网关无响应", gw.Error)
	}
	if !strings.Contains(gw.Note, "容器") {
		t.Errorf("Note 应提示容器/受限网络可能性: %q", gw.Note)
	}
	if tcpCalls != len(gatewayTCPPorts) {
		t.Errorf("tcp 调用次数 = %d, want %d", tcpCalls, len(gatewayTCPPorts))
	}
}

func TestMeasureGatewayNotFound(t *testing.T) {
	probers := &proberFuncs{
		gateway: func(ctx context.Context) string { return "" },
	}
	opts := LatencyOptions{Count: 3, Timeout: 100 * time.Millisecond, IncludeGateway: true}
	res := measureLatency(context.Background(), opts, "", "node", probers, nil)
	gw := res.Targets[0]
	if gw.Sent != 0 || gw.Error != "未能识别默认网关" {
		t.Errorf("未识别网关时应跳过并说明: %+v", gw)
	}
}

func TestMeasureLatencyCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	probers := &proberFuncs{
		http: func(pctx context.Context, rawURL string, timeout time.Duration) (time.Duration, error) {
			cancel()
			<-pctx.Done()
			return 0, pctx.Err()
		},
	}
	opts := LatencyOptions{Count: 5, Interval: 10 * time.Millisecond, Timeout: time.Second, IncludeGateway: false}
	start := time.Now()
	res := measureLatency(ctx, opts, "https://example.test/lat", "node", probers, nil)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("取消后应立即返回，耗时 %s", elapsed)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Errorf("ctx.Err() = %v, want context.Canceled", ctx.Err())
	}
	if len(res.Targets) != 0 {
		t.Errorf("取消时未完成的目标不应写入结果: %+v", res.Targets)
	}
}

func TestProbeICMPGraceful(t *testing.T) {
	rtt, err := probeICMP(context.Background(), "127.0.0.1", 200*time.Millisecond)
	if err == nil {
		if rtt < 0 {
			t.Errorf("ICMP 成功时 rtt = %s, want >= 0", rtt)
		}
		return
	}
	if err.Error() == "" {
		t.Error("ICMP 失败时应返回明确错误信息")
	}
}
