// Package diagnose 实现 NetDoctor 的只读网络诊断能力。
package diagnose

import (
	"time"

	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

// CheckResult 是单个诊断检查项的结构化结果。
type CheckResult struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Status     string         `json:"status"`   // ok | warn | fail | skip
	Severity   string         `json:"severity"` // info | warn | critical
	Evidence   []string       `json:"evidence"`
	Metrics    map[string]any `json:"metrics"`
	Error      string         `json:"error,omitempty"`
	DurationMs int64          `json:"duration_ms"`
}

// GatewayRTT 是网关延迟探测结果。
type GatewayRTT struct {
	Address  string  `json:"address"`
	Method   string  `json:"method"`
	Sent     int     `json:"sent"`
	Received int     `json:"received"`
	LossPct  float64 `json:"loss_pct"`
	MinMs    float64 `json:"min_ms"`
	AvgMs    float64 `json:"avg_ms"`
	P95Ms    float64 `json:"p95_ms"`
	JitterMs float64 `json:"jitter_ms"`
	Error    string  `json:"error,omitempty"`
	Note     string  `json:"note,omitempty"`
}

// LocalResult 是本机连接与链路识别结果。
type LocalResult struct {
	Interfaces        []sysinfo.InterfaceInfo `json:"interfaces"`
	Gateway           string                  `json:"gateway,omitempty"`
	GatewayRTT        *GatewayRTT             `json:"gateway_rtt,omitempty"`
	PrimaryInterface  *sysinfo.InterfaceInfo  `json:"primary_interface,omitempty"`
	WiFi              *sysinfo.WirelessInfo   `json:"wifi,omitempty"`
	Wired100M         bool                    `json:"wired_100m"`
	VirtualInterfaces []string                `json:"virtual_interfaces,omitempty"`
	TUNInterfaces     []string                `json:"tun_interfaces,omitempty"`
	Note              string                  `json:"note,omitempty"`
}

// DNSResolverResult 是某个 DNS 解析器对单个域名的解析结果。
type DNSResolverResult struct {
	Name       string   `json:"name"`
	Address    string   `json:"address"`
	Region     string   `json:"region"`
	DurationMs float64  `json:"duration_ms"`
	IPs        []string `json:"ips,omitempty"`
	Error      string   `json:"error,omitempty"`
	Slow       bool     `json:"slow,omitempty"`
}

// DNSDomainResult 是单个域名的系统 DNS 与公共 DNS 对比结果。
type DNSDomainResult struct {
	Domain           string              `json:"domain"`
	Category         string              `json:"category"` // domestic | foreign
	SystemIPs        []string            `json:"system_ips,omitempty"`
	SystemDurationMs float64             `json:"system_duration_ms"`
	SystemError      string              `json:"system_error,omitempty"`
	SystemSlow       bool                `json:"system_slow,omitempty"`
	Resolvers        []DNSResolverResult `json:"resolvers"`
	Inconsistent     bool                `json:"inconsistent,omitempty"`
	FailedResolvers  int                 `json:"failed_resolvers,omitempty"`
	SlowResolvers    int                 `json:"slow_resolvers,omitempty"`
}

// DNSResult 是 DNS 对比诊断结果。
type DNSResult struct {
	SystemServers []string          `json:"system_servers"`
	Source        string            `json:"source,omitempty"`
	Domains       []DNSDomainResult `json:"domains"`
	Failed        int               `json:"failed"`
	Slow          int               `json:"slow"`
	Inconsistent  int               `json:"inconsistent"`
	Note          string            `json:"note,omitempty"`
}

// ProxyDetection 是代理/VPN 只读检测结果。
type ProxyDetection struct {
	Env            []sysinfo.EnvProxy `json:"env,omitempty"`
	SystemEnabled  bool               `json:"system_enabled"`
	HTTPProxy      string             `json:"http_proxy,omitempty"`
	HTTPSProxy     string             `json:"https_proxy,omitempty"`
	NoProxy        string             `json:"no_proxy,omitempty"`
	AutoConfigURL  string             `json:"auto_config_url,omitempty"`
	Source         string             `json:"source,omitempty"`
	TUNInterfaces  []string           `json:"tun_interfaces,omitempty"`
	ListeningPorts []int              `json:"listening_ports,omitempty"`
	Processes      []string           `json:"processes,omitempty"`
	Detected       bool               `json:"detected"`
	Note           string             `json:"note,omitempty"`
}

// ConnectionsResult 是 TCP 连接数诊断结果。
type ConnectionsResult struct {
	sysinfo.ConnectionsInfo
	WarnThreshold     int `json:"warn_threshold"`
	CriticalThreshold int `json:"critical_threshold"`
}

// RouteResult 是默认路由与简化 traceroute 结果。
type RouteResult struct {
	Gateway             string                   `json:"gateway,omitempty"`
	Traceroute          sysinfo.TracerouteResult `json:"traceroute"`
	Hops                int                      `json:"hops"`
	TimeoutHops         int                      `json:"timeout_hops"`
	FirstHighLatencyHop *sysinfo.TracerouteHop   `json:"first_high_latency_hop,omitempty"`
	FirstTimeoutHop     *sysinfo.TracerouteHop   `json:"first_timeout_hop,omitempty"`
	ICMPBlocked         bool                     `json:"icmp_blocked,omitempty"`
	Note                string                   `json:"note,omitempty"`
}

// BufferbloatResult 是空闲与下载满载下的延迟增量结果。
type BufferbloatResult struct {
	Node            string    `json:"node,omitempty"`
	IdleRTTsMs      []float64 `json:"idle_rtts_ms,omitempty"`
	LoadedRTTsMs    []float64 `json:"loaded_rtts_ms,omitempty"`
	IdleAvgMs       float64   `json:"idle_avg_ms"`
	LoadedAvgMs     float64   `json:"loaded_avg_ms"`
	DeltaMs         float64   `json:"delta_ms"`
	IdleLossPct     float64   `json:"idle_loss_pct"`
	LoadedLossPct   float64   `json:"loaded_loss_pct"`
	BytesDownloaded int64     `json:"bytes_downloaded"`
	Grade           string    `json:"grade"` // good | moderate | severe | unknown
	Error           string    `json:"error,omitempty"`
	Note            string    `json:"note,omitempty"`
}

// PublicInfoResult 是可选公网信息结果（默认关闭）。
type PublicInfoResult struct {
	Enabled bool   `json:"enabled"`
	IP      string `json:"ip,omitempty"`
	Org     string `json:"org,omitempty"`
	Country string `json:"country,omitempty"`
	City    string `json:"city,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Result 是一次诊断的完整结果。
type Result struct {
	StartedAt   time.Time          `json:"started_at"`
	FinishedAt  time.Time          `json:"finished_at"`
	DurationMs  int64              `json:"duration_ms"`
	Checks      []CheckResult      `json:"checks"`
	Local       *LocalResult       `json:"local,omitempty"`
	DNS         *DNSResult         `json:"dns,omitempty"`
	Proxy       *ProxyDetection    `json:"proxy,omitempty"`
	Connections *ConnectionsResult `json:"connections,omitempty"`
	Route       *RouteResult       `json:"route,omitempty"`
	Bufferbloat *BufferbloatResult `json:"bufferbloat,omitempty"`
	PublicInfo  *PublicInfoResult  `json:"public_info,omitempty"`
	Warnings    []string           `json:"warnings,omitempty"`
}

// Progress 是诊断阶段进度事件。
type Progress struct {
	Stage   string `json:"stage"`
	Status  string `json:"status"`
	Message string `json:"message"`
}
