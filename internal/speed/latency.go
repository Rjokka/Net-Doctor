package speed

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

// latencyGlobalNote 说明延迟探测的方式与局限。
const latencyGlobalNote = "探测方式优先 ICMP，不可用时降级 TCP/HTTP；HTTP 探测含 TCP/TLS 建连与服务器响应，不等同于纯网络 RTT；抖动为相邻成功样本 RTT 差的平均值。"

// gatewayTCPPorts 是网关无法 ICMP 探测时尝试的 TCP 端口。
var gatewayTCPPorts = []int{53, 80, 443, 22, 445}

// proberFuncs 封装各类探测函数，便于在测试中注入替身。
type proberFuncs struct {
	http    func(ctx context.Context, rawURL string, timeout time.Duration) (time.Duration, error)
	tcp     func(ctx context.Context, addr string, timeout time.Duration) (time.Duration, error)
	icmp    func(ctx context.Context, host string, timeout time.Duration) (time.Duration, error)
	gateway func(ctx context.Context) string
}

func defaultProbers(client *http.Client, userAgent string) *proberFuncs {
	if userAgent == "" {
		userAgent = "NetDoctor/dev"
	}
	return &proberFuncs{
		http: func(ctx context.Context, rawURL string, timeout time.Duration) (time.Duration, error) {
			return probeHTTP(ctx, client, rawURL, timeout, userAgent)
		},
		tcp:     probeTCP,
		icmp:    probeICMP,
		gateway: sysinfo.DefaultGateway,
	}
}

// ProbeGateway 测量默认网关延迟（ICMP 优先，不可用时回退 TCP），供诊断模块复用。
func ProbeGateway(ctx context.Context, timeout time.Duration, count int) LatencyTarget {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	if count <= 0 {
		count = 3
	}
	opts := LatencyOptions{
		Count:                  count,
		Interval:               200 * time.Millisecond,
		Timeout:                timeout,
		MaxConsecutiveFailures: 3,
		IncludeGateway:         true,
	}
	return measureGateway(ctx, opts, defaultProbers(nil, "NetDoctor"))
}

// measureLatency 依次测量网关、公共节点与自定义目标。
func measureLatency(ctx context.Context, opts LatencyOptions, publicURL, nodeName string, probers *proberFuncs, emit func(ProgressEvent)) *LatencyResult {
	result := &LatencyResult{
		Node:    nodeName,
		Targets: []LatencyTarget{},
		Note:    latencyGlobalNote,
	}
	if probers == nil {
		probers = defaultProbers(nil, "")
	}

	appendTarget := func(t LatencyTarget) {
		if t.Sent == 0 && ctx.Err() != nil {
			return // 已取消，未实际探测的目标不写入结果
		}
		result.Targets = append(result.Targets, t)
		if emit != nil {
			emit(ProgressEvent{Phase: "latency", Status: "info", Message: summarizeTarget(t)})
		}
	}

	if opts.IncludeGateway {
		appendTarget(measureGateway(ctx, opts, probers))
	}
	if ctx.Err() == nil && publicURL != "" {
		base := LatencyTarget{
			Name:    "公共节点 (" + nodeName + ")",
			Kind:    "public",
			Address: publicURL,
		}
		t := measureSimpleTarget(ctx, opts, base, MethodHTTP, func(pctx context.Context) (time.Duration, error) {
			return probers.http(pctx, publicURL, opts.Timeout)
		}, "HTTP 请求耗时（含 TCP/TLS 建连与服务器响应，不等同于纯网络 RTT）")
		appendTarget(t)
	}
	for _, ct := range opts.CustomTargets {
		if ctx.Err() != nil {
			break
		}
		appendTarget(measureCustomTarget(ctx, opts, ct, probers))
	}
	return result
}

func measureSimpleTarget(ctx context.Context, opts LatencyOptions, base LatencyTarget, method ProbeMethod, probe func(context.Context) (time.Duration, error), note string) LatencyTarget {
	base.Method = method
	base.Note = note
	rtts, sent, received, aborted, firstErr := runProbeLoop(ctx, opts, probe)
	return finalizeTarget(base, rtts, sent, received, aborted, firstErr)
}

// runProbeLoop 按配置次数与间隔执行探测，记录成功 RTT（毫秒）与失败次数。
func runProbeLoop(ctx context.Context, opts LatencyOptions, probe func(context.Context) (time.Duration, error)) (rtts []float64, sent, received int, aborted bool, firstErr error) {
	consecutiveFailures := 0
	for i := 0; i < opts.Count; i++ {
		if ctx.Err() != nil {
			break
		}
		probeCtx, cancel := context.WithTimeout(ctx, opts.Timeout)
		rtt, err := probe(probeCtx)
		cancel()
		if err == nil {
			sent++
			received++
			rtts = append(rtts, rttMs(rtt))
			consecutiveFailures = 0
		} else {
			if ctx.Err() != nil {
				break // 整体取消/超时，不计入丢包
			}
			sent++
			consecutiveFailures++
			if firstErr == nil {
				firstErr = err
			}
			if errors.Is(err, errICMPUnavailable) {
				aborted = true
				break
			}
			if opts.MaxConsecutiveFailures > 0 && consecutiveFailures >= opts.MaxConsecutiveFailures {
				aborted = true
				break
			}
		}
		if i < opts.Count-1 && !sleepContext(ctx, opts.Interval) {
			break
		}
	}
	return rtts, sent, received, aborted, firstErr
}

func finalizeTarget(base LatencyTarget, rtts []float64, sent, received int, aborted bool, err error) LatencyTarget {
	base.Sent = sent
	base.Received = received
	if sent > 0 {
		base.LossPct = roundTo(float64(sent-received)/float64(sent)*100, 2)
	}
	base.MinMs, base.AvgMs, base.P95Ms, base.JitterMs = SummarizeRTTs(rtts)
	base.Aborted = aborted
	if err != nil && (received == 0 || aborted) {
		base.Error = err.Error()
	}
	return base
}

func measureGateway(ctx context.Context, opts LatencyOptions, probers *proberFuncs) LatencyTarget {
	base := LatencyTarget{Name: "网关", Kind: "gateway"}
	gw := probers.gateway(ctx)
	if gw == "" {
		if ctx.Err() != nil {
			return base
		}
		base.Error = "未能识别默认网关"
		base.Note = "已跳过网关探测"
		return base
	}
	base.Address = gw

	detectTimeout := opts.Timeout
	if detectTimeout > time.Second {
		detectTimeout = time.Second
	}

	// 先尝试 ICMP；成功则用 ICMP 完成剩余探测。
	rtt, icmpErr := probers.icmp(ctx, gw, detectTimeout)
	if ctx.Err() != nil {
		return base
	}
	if icmpErr == nil {
		base.Method = MethodICMP
		base.Note = "ICMP 回显（纯网络层 RTT）"
		rtts := []float64{rttMs(rtt)}
		sent, received := 1, 1
		aborted := false
		var loopErr error
		if opts.Count > 1 {
			moreOpts := opts
			moreOpts.Count = opts.Count - 1
			more, s, r, a, e := runProbeLoop(ctx, moreOpts, func(pctx context.Context) (time.Duration, error) {
				return probers.icmp(pctx, gw, opts.Timeout)
			})
			rtts = append(rtts, more...)
			sent += s
			received += r
			aborted = a
			loopErr = e
		}
		return finalizeTarget(base, rtts, sent, received, aborted, loopErr)
	}

	// ICMP 不可用或被屏蔽：尝试常见 TCP 端口（连接被拒绝同样代表网关可达）。
	tcpTimeout := detectTimeout
	if tcpTimeout > 400*time.Millisecond {
		tcpTimeout = 400 * time.Millisecond
	}
	for _, port := range gatewayTCPPorts {
		addr := net.JoinHostPort(gw, strconv.Itoa(port))
		tcpRTT, tcpErr := probers.tcp(ctx, addr, tcpTimeout)
		if ctx.Err() != nil {
			return base
		}
		if tcpErr != nil {
			continue
		}
		base.Method = MethodTCP
		base.Address = addr
		base.Note = fmt.Sprintf("TCP 连接耗时（端口 %d；连接被拒绝也计为可达）。ICMP 情况: %s", port, describeICMPError(icmpErr))
		rtts := []float64{rttMs(tcpRTT)}
		sent, received := 1, 1
		aborted := false
		var loopErr error
		if opts.Count > 1 {
			moreOpts := opts
			moreOpts.Count = opts.Count - 1
			more, s, r, a, e := runProbeLoop(ctx, moreOpts, func(pctx context.Context) (time.Duration, error) {
				return probers.tcp(pctx, addr, opts.Timeout)
			})
			rtts = append(rtts, more...)
			sent += s
			received += r
			aborted = a
			loopErr = e
		}
		return finalizeTarget(base, rtts, sent, received, aborted, loopErr)
	}

	base.Sent = 1
	base.LossPct = 100
	base.Aborted = true
	base.Error = fmt.Sprintf("网关无响应（ICMP: %s；TCP 端口 %v 均无响应）", describeICMPError(icmpErr), gatewayTCPPorts)
	base.Note = "ICMP 不可用且网关未响应 TCP 探测端口；容器或受限网络中常见，不一定是故障"
	return base
}

func describeICMPError(err error) string {
	if err == nil {
		return "正常"
	}
	if errors.Is(err, errICMPUnavailable) {
		return "不可用（权限或系统限制）"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "超时（可能被网关屏蔽）"
	}
	return err.Error()
}

func measureCustomTarget(ctx context.Context, opts LatencyOptions, ct CustomTarget, probers *proberFuncs) LatencyTarget {
	name := strings.TrimSpace(ct.Name)
	if name == "" {
		name = ct.URL
	}
	base := LatencyTarget{Name: name, Kind: "custom", Address: ct.URL}
	u, err := url.Parse(ct.URL)
	if err != nil {
		base.Error = "无效的目标 URL: " + err.Error()
		base.Note = "已跳过"
		return base
	}
	switch u.Scheme {
	case "http", "https":
		return measureSimpleTarget(ctx, opts, base, MethodHTTP, func(pctx context.Context) (time.Duration, error) {
			return probers.http(pctx, ct.URL, opts.Timeout)
		}, "HTTP 请求耗时（含 TCP/TLS 建连与服务器响应，不等同于纯网络 RTT）")
	case "tcp":
		base.Address = u.Host
		return measureSimpleTarget(ctx, opts, base, MethodTCP, func(pctx context.Context) (time.Duration, error) {
			return probers.tcp(pctx, u.Host, opts.Timeout)
		}, "TCP 连接耗时（连接被拒绝也计为可达）")
	case "icmp":
		host := u.Hostname()
		base.Address = host
		return measureSimpleTarget(ctx, opts, base, MethodICMP, func(pctx context.Context) (time.Duration, error) {
			return probers.icmp(pctx, host, opts.Timeout)
		}, "ICMP 回显（纯网络层 RTT）")
	default:
		base.Error = fmt.Sprintf("不支持的探测协议 %q", u.Scheme)
		base.Note = "已跳过"
		return base
	}
}

// probeHTTP 发送一次 GET 请求并测量到响应头的耗时（TTFB）。
// 注意：该耗时包含 TCP/TLS 建连与服务器处理时间，不等同于纯网络 RTT。
func probeHTTP(ctx context.Context, client *http.Client, rawURL string, timeout time.Duration, userAgent string) (time.Duration, error) {
	if client == nil {
		client = http.DefaultClient
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(pctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, err
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache")

	start := time.Now()
	resp, err := client.Do(req)
	elapsed := time.Since(start)
	if err != nil {
		return 0, err
	}
	// 探测连接默认禁用 keep-alive，读取响应体没有复用收益；
	// 直接关闭响应体，避免响应体停滞时把探测阻塞到超时。
	_ = resp.Body.Close()
	return elapsed, nil
}

// probeTCP 测量到 addr 的 TCP 建连耗时。连接被拒绝（RST）同样说明主机可达，计入成功。
func probeTCP(ctx context.Context, addr string, timeout time.Duration) (time.Duration, error) {
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	conn, err := (&net.Dialer{}).DialContext(pctx, "tcp", addr)
	elapsed := time.Since(start)
	if err == nil {
		_ = conn.Close()
		return elapsed, nil
	}
	if isConnRefused(err) {
		return elapsed, nil
	}
	return 0, err
}

func isConnRefused(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "actively refused") ||
		strings.Contains(msg, "refused")
}

func rttMs(d time.Duration) float64 {
	return float64(d.Nanoseconds()) / 1e6
}

func sleepContext(ctx context.Context, d time.Duration) bool {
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

func summarizeTarget(t LatencyTarget) string {
	if t.Sent == 0 {
		if t.Error != "" {
			return t.Name + " 跳过: " + t.Error
		}
		return t.Name + " 跳过"
	}
	if t.Received == 0 {
		return fmt.Sprintf("%s 不可达（%s）", t.Name, t.Error)
	}
	return fmt.Sprintf("%s 平均 %.2f ms，P95 %.2f ms，抖动 %.2f ms，丢包 %.2f%%", t.Name, t.AvgMs, t.P95Ms, t.JitterMs, t.LossPct)
}
