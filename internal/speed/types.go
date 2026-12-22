// Package speed 实现 NetDoctor 的测速引擎：延迟/抖动/丢包、下载、上传与节点回退。
package speed

import "time"

// SchemaVersion 是测速结果 JSON 的结构版本。
const SchemaVersion = 1

// Node 描述一个测速节点。
type Node struct {
	Name        string `json:"name"`
	LatencyURL  string `json:"latency_url,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
	UploadURL   string `json:"upload_url,omitempty"`
}

// ProbeMethod 是延迟探测方式。
type ProbeMethod string

const (
	// MethodICMP 表示 ICMP 回显探测。
	MethodICMP ProbeMethod = "icmp"
	// MethodTCP 表示 TCP 建连耗时探测。
	MethodTCP ProbeMethod = "tcp"
	// MethodHTTP 表示 HTTP 请求耗时（TTFB）探测。
	MethodHTTP ProbeMethod = "http"
)

// LatencyTarget 是单个目标的延迟/抖动/丢包结果。
type LatencyTarget struct {
	Name     string      `json:"name"`
	Kind     string      `json:"kind"` // gateway | public | custom
	Address  string      `json:"address"`
	Method   ProbeMethod `json:"method"`
	Sent     int         `json:"sent"`
	Received int         `json:"received"`
	LossPct  float64     `json:"loss_pct"`
	MinMs    float64     `json:"min_ms"`
	AvgMs    float64     `json:"avg_ms"`
	P95Ms    float64     `json:"p95_ms"`
	JitterMs float64     `json:"jitter_ms"`
	Aborted  bool        `json:"aborted,omitempty"`
	Error    string      `json:"error,omitempty"`
	Note     string      `json:"note"`
}

// LatencyResult 是延迟阶段的结果。
type LatencyResult struct {
	Node    string          `json:"node,omitempty"`
	Targets []LatencyTarget `json:"targets"`
	Note    string          `json:"note"`
}

// Sample 是速率曲线上的一个采样点。
type Sample struct {
	TMs  int64   `json:"t_ms"` // 采样窗口结束时间（相对稳态开始，毫秒）
	Mbps float64 `json:"mbps"`
}

// ThroughputResult 是一次吞吐测量的结果。
type ThroughputResult struct {
	Connections    int      `json:"connections"`
	Bytes          int64    `json:"bytes"`
	WarmupBytes    int64    `json:"warmup_bytes"`
	ElapsedSeconds float64  `json:"elapsed_seconds"`
	Mbps           float64  `json:"mbps"`
	PeakMbps       float64  `json:"peak_mbps"`
	Samples        []Sample `json:"samples"`
}

// DownloadResult 是下载阶段的结果（多连接 + 可选单连接对比）。
type DownloadResult struct {
	Node               string            `json:"node"`
	ChunkBytes         int               `json:"chunk_bytes"`
	Multi              ThroughputResult  `json:"multi"`
	Single             *ThroughputResult `json:"single,omitempty"`
	SingleToMultiRatio *float64          `json:"single_to_multi_ratio,omitempty"`
	SingleError        string            `json:"single_error,omitempty"`
}

// UploadResult 是上传阶段的结果。
type UploadResult struct {
	Node       string `json:"node"`
	ChunkBytes int    `json:"chunk_bytes"`
	ThroughputResult
}

// FallbackEvent 记录一次节点切换。
type FallbackEvent struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	Reason string    `json:"reason"`
	Phase  string    `json:"phase"` // node_select | download | upload
	At     time.Time `json:"at"`
}

// Result 是一次测速的完整结果。
type Result struct {
	SchemaVersion        int             `json:"schema_version"`
	ToolVersion          string          `json:"tool_version"`
	StartedAt            time.Time       `json:"started_at"`
	FinishedAt           time.Time       `json:"finished_at"`
	TotalDurationSeconds float64         `json:"total_duration_seconds"`
	Node                 Node            `json:"node"`
	NodeFallbacks        []FallbackEvent `json:"node_fallbacks,omitempty"`
	Latency              *LatencyResult  `json:"latency,omitempty"`
	Download             *DownloadResult `json:"download,omitempty"`
	Upload               *UploadResult   `json:"upload,omitempty"`
	Warnings             []string        `json:"warnings,omitempty"`
	Failures             []string        `json:"failures,omitempty"`
	Cancelled            bool            `json:"cancelled,omitempty"`
}

// ProgressEvent 是测速过程中的进度事件。
type ProgressEvent struct {
	Phase   string `json:"phase"`
	Status  string `json:"status"` // start | info | done | failed
	Message string `json:"message"`
}

// CustomTarget 是自定义延迟探测目标。
type CustomTarget struct {
	Name string
	URL  string // http(s)://、tcp://host:port 或 icmp://host
}

// LatencyOptions 是延迟探测配置。
type LatencyOptions struct {
	Count                  int
	Interval               time.Duration
	Timeout                time.Duration
	MaxConsecutiveFailures int
	IncludeGateway         bool
	CustomTargets          []CustomTarget
}

// Options 是测速引擎的输入参数。
type Options struct {
	Duration          time.Duration
	Warmup            time.Duration
	Connections       int
	SingleCompare     bool
	Download          bool
	Upload            bool
	ChunkBytes        int
	UploadChunkBytes  int
	SampleInterval    time.Duration
	NodeSelectTimeout time.Duration
	UseEnvProxy       bool
	Nodes             []Node
	Latency           LatencyOptions
	ToolVersion       string
	UserAgent         string
	Progress          func(ProgressEvent)
	// Now 用于测试注入时钟；为空时使用 time.Now。
	Now func() time.Time
}
