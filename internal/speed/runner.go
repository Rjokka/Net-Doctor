package speed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

const (
	maxConnections  = 64
	minChunkSize    = 1024
	maxChunkSize    = 1 << 30
	maxLatencyCount = 1000
	defaultUA       = "NetDoctor/dev"
)

// Runner 负责编排一次完整测速（节点选择 → 延迟 → 下载 → 上传）。
type Runner struct {
	opts        Options
	now         func() time.Time
	client      *http.Client
	probeClient *http.Client
	probers     *proberFuncs
	result      *Result
	nodes       []Node
	nodeIdx     int
}

// Run 执行一次测速。返回的 Result 在部分失败或被取消时也可能非空，调用方应同时检查 err。
func Run(ctx context.Context, opts Options) (*Result, error) {
	if err := opts.validate(); err != nil {
		return nil, fmt.Errorf("测速参数无效: %w", err)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.UserAgent == "" {
		opts.UserAgent = defaultUA
	}

	r := &Runner{
		opts:    opts,
		now:     opts.Now,
		nodes:   append([]Node(nil), opts.Nodes...),
		client:  &http.Client{Transport: newTransport(opts.UseEnvProxy, true)},
		result:  &Result{},
		nodeIdx: -1,
	}
	r.probeClient = &http.Client{Transport: newTransport(opts.UseEnvProxy, false)}
	defer r.client.CloseIdleConnections()
	defer r.probeClient.CloseIdleConnections()
	r.probers = &proberFuncs{
		http: func(ctx context.Context, rawURL string, timeout time.Duration) (time.Duration, error) {
			return probeHTTP(ctx, r.probeClient, rawURL, timeout, opts.UserAgent)
		},
		tcp:     probeTCP,
		icmp:    probeICMP,
		gateway: sysinfo.DefaultGateway,
	}

	start := r.now()
	res := &Result{
		SchemaVersion: SchemaVersion,
		ToolVersion:   opts.ToolVersion,
		StartedAt:     start,
		NodeFallbacks: []FallbackEvent{},
		Warnings:      []string{},
		Failures:      []string{},
	}
	r.result = res

	if opts.UseEnvProxy {
		if name, ok := envProxyConfigured(); ok {
			r.warn(fmt.Sprintf("检测到环境变量 %s，测速流量将经过代理，结果反映代理链路而非本机直连带宽；可在配置中设置 speed.use_env_proxy: false 强制直连", name))
		}
	}

	r.emit("init", "start", "开始测速")
	if err := r.selectNode(ctx); err != nil {
		if ctx.Err() != nil {
			res.Cancelled = true
			res.FinishedAt = r.now()
			res.TotalDurationSeconds = roundTo(res.FinishedAt.Sub(start).Seconds(), 3)
			return res, ctx.Err()
		}
		res.FinishedAt = r.now()
		res.TotalDurationSeconds = roundTo(res.FinishedAt.Sub(start).Seconds(), 3)
		return res, err
	}

	if ctx.Err() == nil {
		r.runLatency(ctx)
	}
	if opts.Download && ctx.Err() == nil {
		r.runDownload(ctx)
	}
	if opts.Upload && ctx.Err() == nil {
		r.runUpload(ctx)
	}

	res.FinishedAt = r.now()
	res.TotalDurationSeconds = roundTo(res.FinishedAt.Sub(start).Seconds(), 3)
	if ctx.Err() != nil {
		res.Cancelled = true
		r.emit("done", "cancelled", "测速已取消")
		return res, ctx.Err()
	}
	r.emit("done", "done", "测速完成")
	return res, nil
}

func (o Options) validate() error {
	var errs []error
	if o.Duration <= 0 {
		errs = append(errs, fmt.Errorf("duration 必须大于 0，当前为 %s", o.Duration))
	}
	if o.Warmup < 0 {
		errs = append(errs, fmt.Errorf("warmup 不能为负数，当前为 %s", o.Warmup))
	}
	if o.Duration > 0 && o.Warmup >= o.Duration {
		errs = append(errs, fmt.Errorf("warmup（%s）必须小于 duration（%s）", o.Warmup, o.Duration))
	}
	if o.Connections < 1 || o.Connections > maxConnections {
		errs = append(errs, fmt.Errorf("connections 必须在 1–%d 之间，当前为 %d", maxConnections, o.Connections))
	}
	if o.ChunkBytes < minChunkSize || o.ChunkBytes > maxChunkSize {
		errs = append(errs, fmt.Errorf("chunk_bytes 必须在 %d–%d 之间，当前为 %d", minChunkSize, maxChunkSize, o.ChunkBytes))
	}
	if o.UploadChunkBytes < minChunkSize || o.UploadChunkBytes > maxChunkSize {
		errs = append(errs, fmt.Errorf("upload_chunk_bytes 必须在 %d–%d 之间，当前为 %d", minChunkSize, maxChunkSize, o.UploadChunkBytes))
	}
	if o.SampleInterval <= 0 {
		errs = append(errs, fmt.Errorf("sample_interval 必须大于 0，当前为 %s", o.SampleInterval))
	}
	if o.NodeSelectTimeout <= 0 {
		errs = append(errs, fmt.Errorf("node_select_timeout 必须大于 0，当前为 %s", o.NodeSelectTimeout))
	}
	if len(o.Nodes) == 0 {
		errs = append(errs, errors.New("至少需要一个测速节点"))
	}
	for i, n := range o.Nodes {
		if strings.TrimSpace(n.Name) == "" {
			errs = append(errs, fmt.Errorf("nodes[%d].name 不能为空", i))
		}
		if n.LatencyURL == "" && n.DownloadURL == "" && n.UploadURL == "" {
			errs = append(errs, fmt.Errorf("nodes[%d] 至少需要配置一个 URL", i))
		}
	}
	if o.Latency.Count < 1 || o.Latency.Count > maxLatencyCount {
		errs = append(errs, fmt.Errorf("latency.count 必须在 1–%d 之间，当前为 %d", maxLatencyCount, o.Latency.Count))
	}
	if o.Latency.Interval < 0 {
		errs = append(errs, fmt.Errorf("latency.interval 不能为负数，当前为 %s", o.Latency.Interval))
	}
	if o.Latency.Timeout <= 0 {
		errs = append(errs, fmt.Errorf("latency.timeout 必须大于 0，当前为 %s", o.Latency.Timeout))
	}
	if o.Latency.MaxConsecutiveFailures < 0 {
		errs = append(errs, fmt.Errorf("latency.max_consecutive_failures 不能为负数，当前为 %d", o.Latency.MaxConsecutiveFailures))
	}
	return errors.Join(errs...)
}

func newTransport(useEnvProxy, keepAlive bool) *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	t := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     false,
		MaxIdleConns:          128,
		MaxIdleConnsPerHost:   128,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableCompression:    true,
		DisableKeepAlives:     !keepAlive,
		ReadBufferSize:        64 * 1024,
		WriteBufferSize:       64 * 1024,
	}
	if useEnvProxy {
		t.Proxy = http.ProxyFromEnvironment
	}
	return t
}

func envProxyConfigured() (string, bool) {
	for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if os.Getenv(name) != "" {
			return name, true
		}
	}
	return "", false
}

func (r *Runner) selectNode(ctx context.Context) error {
	type failedNode struct {
		name   string
		reason string
		at     time.Time
	}
	var failed []failedNode
	var reasons []string

	for i, node := range r.nodes {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		probeURL := node.LatencyURL
		if probeURL == "" && node.DownloadURL != "" {
			probeURL = strings.ReplaceAll(node.DownloadURL, "{bytes}", "0")
		}
		if probeURL == "" && node.UploadURL == "" {
			reason := "节点未配置可探测的 URL"
			failed = append(failed, failedNode{name: node.Name, reason: reason, at: r.now()})
			reasons = append(reasons, fmt.Sprintf("%s: %s", node.Name, reason))
			r.warn(fmt.Sprintf("节点 %s 健康检查失败: %s", node.Name, reason))
			continue
		}

		r.emit("node", "info", fmt.Sprintf("检查测速节点 %s ...", node.Name))
		var err error
		if probeURL != "" {
			err = r.checkNode(ctx, probeURL)
		} else {
			// 仅配置 upload_url 的节点：上传端点通常只接受 POST，改用 TCP 建连检查可达性，
			// 避免 GET 上传地址返回 400/405 被误判为不可达。
			err = r.checkNodeTCP(ctx, node.UploadURL)
		}
		if err == nil {
			r.nodeIdx = i
			r.result.Node = node
			for _, f := range failed {
				event := FallbackEvent{From: f.name, To: node.Name, Reason: f.reason, Phase: "node_select", At: f.at}
				r.result.NodeFallbacks = append(r.result.NodeFallbacks, event)
				r.warn(fmt.Sprintf("节点 %s 不可用（%s），已切换到备选节点 %s", f.name, f.reason, node.Name))
			}
			r.emit("node", "done", fmt.Sprintf("使用测速节点 %s", node.Name))
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		reason := err.Error()
		failed = append(failed, failedNode{name: node.Name, reason: reason, at: r.now()})
		reasons = append(reasons, fmt.Sprintf("%s: %s", node.Name, reason))
		r.warn(fmt.Sprintf("节点 %s 健康检查失败: %s", node.Name, reason))
	}

	err := fmt.Errorf("所有测速节点均不可达（%s）；请检查本机网络连接、代理设置或更换节点", strings.Join(reasons, "；"))
	r.addFailure(err.Error())
	r.emit("node", "failed", "所有测速节点均不可达")
	return err
}

// checkNodeTCP 对仅配置 upload_url 的节点做 TCP 建连可达性检查。
func (r *Runner) checkNodeTCP(ctx context.Context, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("解析上传 URL 失败: %w", err)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("上传 URL %q 缺少主机名", rawURL)
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	addr := net.JoinHostPort(host, port)

	pctx, cancel := context.WithTimeout(ctx, r.opts.NodeSelectTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(pctx, "tcp", addr)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("节点探测超时（%s）", r.opts.NodeSelectTimeout)
		}
		return fmt.Errorf("节点探测失败: %w", err)
	}
	_ = conn.Close()
	return nil
}

func (r *Runner) checkNode(ctx context.Context, rawURL string) error {
	pctx, cancel := context.WithTimeout(ctx, r.opts.NodeSelectTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(pctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", r.opts.UserAgent)
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := r.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("节点探测超时（%s）", r.opts.NodeSelectTimeout)
		}
		return fmt.Errorf("节点探测失败: %w", err)
	}
	_, _ = io.CopyN(io.Discard, resp.Body, 512)
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return fmt.Errorf("节点返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

func (r *Runner) runLatency(ctx context.Context) {
	r.emit("latency", "start", "开始延迟/抖动/丢包探测")
	publicURL := r.result.Node.LatencyURL
	if publicURL == "" && r.result.Node.DownloadURL != "" {
		// 与节点选择阶段保持一致：未配置 latency_url 时用 download_url 的 bytes=0 探测。
		publicURL = strings.ReplaceAll(r.result.Node.DownloadURL, "{bytes}", "0")
	}
	lat := measureLatency(ctx, r.opts.Latency, publicURL, r.result.Node.Name, r.probers, func(ev ProgressEvent) {
		r.emit(ev.Phase, ev.Status, ev.Message)
	})
	r.result.Latency = lat
	if ctx.Err() == nil {
		r.emit("latency", "done", fmt.Sprintf("延迟探测完成（%d 个目标）", len(lat.Targets)))
	}
}

func (r *Runner) runDownload(ctx context.Context) {
	for {
		node := r.currentNode()
		if node.DownloadURL == "" {
			next, ok := r.switchNode("download", func(n Node) bool { return n.DownloadURL != "" }, "当前节点未配置 download_url")
			if !ok {
				r.addFailure("下载测速失败: 当前节点未配置 download_url 且没有可用的备选节点")
				return
			}
			node = next
		}

		r.emit("download", "start", fmt.Sprintf("开始下载测速（节点 %s，%d 连接）", node.Name, r.opts.Connections))
		dres, err := r.downloadWithNode(ctx, node)
		if err == nil {
			r.result.Download = dres
			if ctx.Err() == nil {
				msg := fmt.Sprintf("下载测速完成: 多连接平均 %.2f Mbps，峰值 %.2f Mbps", dres.Multi.Mbps, dres.Multi.PeakMbps)
				if dres.Single != nil {
					msg += fmt.Sprintf("；单连接平均 %.2f Mbps", dres.Single.Mbps)
				}
				r.emit("download", "done", msg)
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		next, ok := r.switchNode("download", func(n Node) bool { return n.DownloadURL != "" }, err.Error())
		if !ok {
			r.addFailure("下载测速失败: " + err.Error())
			r.emit("download", "failed", "下载测速失败")
			return
		}
		r.emit("download", "info", fmt.Sprintf("下载测速切换到备选节点 %s", next.Name))
	}
}

func (r *Runner) downloadWithNode(ctx context.Context, node Node) (*DownloadResult, error) {
	multi, err := downloadOnce(ctx, r.client, node.DownloadURL, r.opts.Connections, r.opts.Warmup, r.opts.Duration, r.opts.ChunkBytes, r.opts.SampleInterval, r.opts.UserAgent, r.now)
	if err != nil {
		return nil, err
	}
	r.emit("download", "info", fmt.Sprintf("多连接（%d）平均 %.2f Mbps，峰值 %.2f Mbps", multi.Connections, multi.Mbps, multi.PeakMbps))

	dres := &DownloadResult{
		Node:       node.Name,
		ChunkBytes: r.opts.ChunkBytes,
		Multi:      multi,
	}
	if !r.opts.SingleCompare || ctx.Err() != nil {
		return dres, nil
	}

	r.emit("download", "info", "开始单连接对比测速 ...")
	single, serr := downloadOnce(ctx, r.client, node.DownloadURL, 1, r.opts.Warmup, r.opts.Duration, r.opts.ChunkBytes, r.opts.SampleInterval, r.opts.UserAgent, r.now)
	if serr != nil {
		if ctx.Err() != nil {
			return dres, nil
		}
		dres.SingleError = serr.Error()
		r.warn("单连接对比测速失败: " + serr.Error())
		return dres, nil
	}
	dres.Single = &single
	if multi.Mbps > 0 {
		ratio := roundTo(single.Mbps/multi.Mbps, 3)
		dres.SingleToMultiRatio = &ratio
	}
	return dres, nil
}

func (r *Runner) runUpload(ctx context.Context) {
	for {
		node := r.currentNode()
		if node.UploadURL == "" {
			next, ok := r.switchNode("upload", func(n Node) bool { return n.UploadURL != "" }, "当前节点未配置 upload_url")
			if !ok {
				r.addFailure("上传测速失败: 当前节点未配置 upload_url 且没有可用的备选节点")
				r.emit("upload", "failed", "上传测速失败")
				return
			}
			node = next
		}

		r.emit("upload", "start", fmt.Sprintf("开始上传测速（节点 %s，%d 连接）", node.Name, r.opts.Connections))
		ures, err := uploadOnce(ctx, r.client, node.UploadURL, r.opts.Connections, r.opts.Warmup, r.opts.Duration, r.opts.UploadChunkBytes, r.opts.SampleInterval, r.opts.UserAgent, r.now)
		if err == nil {
			r.result.Upload = &UploadResult{
				Node:             node.Name,
				ChunkBytes:       r.opts.UploadChunkBytes,
				ThroughputResult: ures,
			}
			if ctx.Err() == nil {
				r.emit("upload", "done", fmt.Sprintf("上传测速完成: 平均 %.2f Mbps，峰值 %.2f Mbps", ures.Mbps, ures.PeakMbps))
			}
			return
		}
		if ctx.Err() != nil {
			return
		}
		next, ok := r.switchNode("upload", func(n Node) bool { return n.UploadURL != "" }, err.Error())
		if !ok {
			r.addFailure("上传测速失败: " + err.Error())
			r.emit("upload", "failed", "上传测速失败")
			return
		}
		r.emit("upload", "info", fmt.Sprintf("上传测速切换到备选节点 %s", next.Name))
	}
}

func (r *Runner) currentNode() Node {
	if r.nodeIdx < 0 || r.nodeIdx >= len(r.nodes) {
		return Node{}
	}
	return r.nodes[r.nodeIdx]
}

// switchNode 切换到后续第一个满足条件的备选节点，并记录回退事件。
func (r *Runner) switchNode(phase string, supports func(Node) bool, reason string) (Node, bool) {
	from := r.currentNode()
	for j := r.nodeIdx + 1; j < len(r.nodes); j++ {
		candidate := r.nodes[j]
		if !supports(candidate) {
			continue
		}
		r.result.NodeFallbacks = append(r.result.NodeFallbacks, FallbackEvent{
			From:   from.Name,
			To:     candidate.Name,
			Reason: reason,
			Phase:  phase,
			At:     r.now(),
		})
		r.warn(fmt.Sprintf("节点 %s 在 %s 阶段失败（%s），已切换到备选节点 %s", from.Name, phase, reason, candidate.Name))
		r.nodeIdx = j
		r.result.Node = candidate
		return candidate, true
	}
	return Node{}, false
}

func (r *Runner) warn(msg string) {
	r.result.Warnings = append(r.result.Warnings, msg)
}

func (r *Runner) addFailure(msg string) {
	r.result.Failures = append(r.result.Failures, msg)
}

func (r *Runner) emit(phase, status, message string) {
	if r.opts.Progress != nil {
		r.opts.Progress(ProgressEvent{Phase: phase, Status: status, Message: message})
	}
}
