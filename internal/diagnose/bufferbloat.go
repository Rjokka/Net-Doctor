package diagnose

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// MeasureBufferbloat 测量空闲延迟与下载满载延迟增量，供一键体检与诊断复用。
func MeasureBufferbloat(ctx context.Context, opts Options) (BufferbloatResult, CheckResult) {
	opts = opts.withDefaults()
	return runBufferbloat(ctx, opts)
}

func runBufferbloat(ctx context.Context, opts Options) (BufferbloatResult, CheckResult) {
	t0 := time.Now()
	cfg := opts.Bufferbloat
	out := BufferbloatResult{Grade: "unknown", Note: "空闲与下载满载期间分别探测节点延迟；结果受测速节点与代理链路影响"}
	check := CheckResult{
		ID:         "bufferbloat",
		Title:      "Bufferbloat（空闲 vs 满载延迟）",
		Status:     "skip",
		Severity:   "info",
		Evidence:   []string{},
		Metrics:    map[string]any{},
		DurationMs: 0,
	}

	var node *speedNode
	for i := range opts.Nodes {
		n := opts.Nodes[i]
		if n.LatencyURL != "" && n.DownloadURL != "" {
			node = &speedNode{name: n.Name, latencyURL: n.LatencyURL, downloadURL: n.DownloadURL}
			break
		}
	}
	if node == nil {
		out.Error = "未配置同时包含 latency_url 与 download_url 的测速节点"
		check.Error = out.Error
		check.Evidence = []string{out.Error}
		check.DurationMs = time.Since(t0).Milliseconds()
		return out, check
	}
	out.Node = node.name
	check.Metrics["node"] = node.name

	client := opts.HTTPClient
	closeIdle := false
	if client == nil {
		tr := &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConnsPerHost: 16,
			DisableCompression:  true,
		}
		if cfg.UseEnvProxy {
			tr.Proxy = http.ProxyFromEnvironment
		}
		client = &http.Client{Transport: tr}
		closeIdle = true
	}
	if closeIdle {
		defer client.CloseIdleConnections()
	}

	// 1) 空闲延迟
	idleRTTs, _, idleAttempts := probeSeries(ctx, client, node.latencyURL, cfg.IdleProbes, cfg.ProbeTimeout, 120*time.Millisecond)
	out.IdleRTTsMs = idleRTTs
	out.IdleLossPct = lossPct(idleAttempts, len(idleRTTs))

	// 2) 下载满载
	loadURL := strings.ReplaceAll(node.downloadURL, "{bytes}", strconv.Itoa(cfg.ChunkBytes))
	loadCtx, cancelLoad := context.WithTimeout(ctx, cfg.LoadDuration)
	defer cancelLoad()
	var bytesDownloaded atomic.Int64
	var loadWG sync.WaitGroup
	for i := 0; i < cfg.Connections; i++ {
		loadWG.Add(1)
		go func() {
			defer loadWG.Done()
			buf := make([]byte, 32*1024)
			for loadCtx.Err() == nil {
				req, err := http.NewRequestWithContext(loadCtx, http.MethodGet, loadURL, nil)
				if err != nil {
					return
				}
				req.Header.Set("User-Agent", "NetDoctor")
				req.Header.Set("Accept-Encoding", "identity")
				req.Header.Set("Cache-Control", "no-cache")
				resp, err := client.Do(req)
				if err != nil {
					if loadCtx.Err() != nil {
						return
					}
					select {
					case <-loadCtx.Done():
						return
					case <-time.After(100 * time.Millisecond):
					}
					continue
				}
				if resp.StatusCode < 200 || resp.StatusCode >= 300 {
					_, _ = io.CopyN(io.Discard, resp.Body, 1024)
					_ = resp.Body.Close()
					select {
					case <-loadCtx.Done():
						return
					case <-time.After(100 * time.Millisecond):
					}
					continue
				}
				n, _ := io.CopyBuffer(io.Discard, resp.Body, buf)
				bytesDownloaded.Add(n)
				_ = resp.Body.Close()
			}
		}()
	}

	// 等待负载建立后开始探测
	ramp := cfg.LoadDuration / 5
	if ramp > 500*time.Millisecond {
		ramp = 500 * time.Millisecond
	}
	if !sleepCtx(ctx, ramp) {
		cancelLoad()
		loadWG.Wait()
		out.Error = "测量已取消"
		check.Status = "skip"
		check.Error = out.Error
		check.Evidence = []string{out.Error}
		check.DurationMs = time.Since(t0).Milliseconds()
		return out, check
	}
	interval := cfg.LoadDuration / time.Duration(cfg.LoadProbes+1)
	if interval < 50*time.Millisecond {
		interval = 50 * time.Millisecond
	}
	loadedRTTs, _, loadedAttempts := probeSeries(loadCtx, client, node.latencyURL, cfg.LoadProbes, cfg.ProbeTimeout, interval)
	cancelLoad()
	loadWG.Wait()

	out.LoadedRTTsMs = loadedRTTs
	out.LoadedLossPct = lossPct(loadedAttempts, len(loadedRTTs))
	out.BytesDownloaded = bytesDownloaded.Load()

	if len(idleRTTs) == 0 || len(loadedRTTs) == 0 {
		out.Error = fmt.Sprintf("探测不足：空闲成功 %d/%d，满载成功 %d/%d", len(idleRTTs), idleAttempts, len(loadedRTTs), loadedAttempts)
		if ctx.Err() != nil {
			out.Error = "测量已取消或超时: " + ctx.Err().Error()
		}
		check.Error = out.Error
		check.Evidence = []string{out.Error}
		check.Metrics["idle_success"] = len(idleRTTs)
		check.Metrics["loaded_success"] = len(loadedRTTs)
		check.Metrics["bytes_downloaded"] = out.BytesDownloaded
		check.DurationMs = time.Since(t0).Milliseconds()
		return out, check
	}
	if out.BytesDownloaded == 0 {
		out.Error = "满载阶段未测得下载数据，无法计算 Bufferbloat"
		check.Error = out.Error
		check.Evidence = []string{out.Error}
		check.DurationMs = time.Since(t0).Milliseconds()
		return out, check
	}

	out.IdleAvgMs = round2(avg(idleRTTs))
	out.LoadedAvgMs = round2(avg(loadedRTTs))
	out.DeltaMs = round2(out.LoadedAvgMs - out.IdleAvgMs)
	switch {
	case out.DeltaMs <= float64(cfg.ModerateDeltaMs):
		out.Grade = "good"
		check.Status, check.Severity = "ok", "info"
	case out.DeltaMs <= float64(cfg.SevereDeltaMs):
		out.Grade = "moderate"
		check.Status, check.Severity = "warn", "warn"
	default:
		out.Grade = "severe"
		check.Status, check.Severity = "fail", "critical"
	}

	check.Evidence = []string{
		fmt.Sprintf("空闲延迟: 平均 %.2f ms（丢包 %.1f%%）", out.IdleAvgMs, out.IdleLossPct),
		fmt.Sprintf("下载满载延迟: 平均 %.2f ms（丢包 %.1f%%，下载 %.1f MB）", out.LoadedAvgMs, out.LoadedLossPct, float64(out.BytesDownloaded)/(1024*1024)),
		fmt.Sprintf("延迟增量: %+.2f ms（评级 %s；阈值 moderate=%dms, severe=%dms）", out.DeltaMs, out.Grade, cfg.ModerateDeltaMs, cfg.SevereDeltaMs),
	}
	if cfg.UseEnvProxy {
		check.Evidence = append(check.Evidence, "测速流量可能经过代理，结果反映代理链路")
	}
	check.Metrics["idle_avg_ms"] = out.IdleAvgMs
	check.Metrics["loaded_avg_ms"] = out.LoadedAvgMs
	check.Metrics["delta_ms"] = out.DeltaMs
	check.Metrics["idle_loss_pct"] = out.IdleLossPct
	check.Metrics["loaded_loss_pct"] = out.LoadedLossPct
	check.Metrics["bytes_downloaded"] = out.BytesDownloaded
	check.Metrics["grade"] = out.Grade
	check.DurationMs = time.Since(t0).Milliseconds()
	return out, check
}

type speedNode struct {
	name        string
	latencyURL  string
	downloadURL string
}

func probeSeries(ctx context.Context, client *http.Client, url string, count int, timeout, interval time.Duration) (rtts []float64, loss float64, attempts int) {
	for i := 0; i < count; i++ {
		if ctx.Err() != nil {
			break
		}
		attempts++
		dur, err := probeTTFB(ctx, client, url, timeout)
		if err == nil {
			rtts = append(rtts, round2(float64(dur.Microseconds())/1000.0))
		}
		if i < count-1 && !sleepCtx(ctx, interval) {
			break
		}
	}
	return rtts, lossPct(attempts, len(rtts)), attempts
}

func probeTTFB(ctx context.Context, client *http.Client, url string, timeout time.Duration) (time.Duration, error) {
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "NetDoctor")
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache")
	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return elapsed, nil
}

func lossPct(attempts, successes int) float64 {
	if attempts <= 0 {
		return 0
	}
	return round2(float64(attempts-successes) / float64(attempts) * 100)
}

func avg(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

var _ = errors.Is
