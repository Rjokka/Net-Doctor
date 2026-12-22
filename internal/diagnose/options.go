package diagnose

import (
	"context"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

// DNSOptions 是 DNS 对比配置。
type DNSOptions struct {
	Timeout         time.Duration
	SlowThreshold   time.Duration
	DomesticDomains []string
	ForeignDomains  []string
	Resolvers       []ResolverOption
}

// ResolverOption 描述一个公共 DNS 解析器。
type ResolverOption struct {
	Name    string
	Address string
	Region  string
}

// ProxyOptions 是代理检测配置。
type ProxyOptions struct {
	CommonPorts      []int
	PortProbeTimeout time.Duration
	DetectProcesses  bool
}

// ConnectionsOptions 是连接数诊断配置。
type ConnectionsOptions struct {
	WarnThreshold     int
	CriticalThreshold int
	TopN              int
}

// RouteOptions 是路由/traceroute 配置。
type RouteOptions struct {
	MaxHops        int
	Timeout        time.Duration
	HopLatencyWarn time.Duration
	Target         string
}

// BufferbloatOptions 是 Bufferbloat 测量配置。
type BufferbloatOptions struct {
	IdleProbes      int
	LoadProbes      int
	LoadDuration    time.Duration
	Connections     int
	ModerateDeltaMs int
	SevereDeltaMs   int
	ChunkBytes      int
	ProbeTimeout    time.Duration
	UseEnvProxy     bool
}

// PublicInfoOptions 是公网信息配置。
type PublicInfoOptions struct {
	Enabled bool
	URL     string
}

// WiFiThresholds 是 Wi-Fi 信号阈值（dBm）。
type WiFiThresholds struct {
	WeakSignalDBm int
	FairSignalDBm int
}

// WiredThresholds 是有线链路阈值。
type WiredThresholds struct {
	SlowLinkMbps int
}

// Provider 封装诊断依赖的系统采集与网络查询，便于测试注入。
type Provider interface {
	Collect(ctx context.Context) sysinfo.NetworkInfo
	ProbeGateway(ctx context.Context, timeout time.Duration, count int) speed.LatencyTarget
	TCPConnections(ctx context.Context, topN int) sysinfo.ConnectionsInfo
	Traceroute(ctx context.Context, target string, maxHops int, timeout time.Duration) sysinfo.TracerouteResult
	ProxyProcesses(ctx context.Context) []string
	ListeningPorts(ctx context.Context, ports []int, timeout time.Duration) []int
	LookupHost(ctx context.Context, resolverAddress, domain string) ([]string, error)
}

// Options 是诊断输入参数。
type Options struct {
	DNS                DNSOptions
	Proxy              ProxyOptions
	Connections        ConnectionsOptions
	Route              RouteOptions
	Bufferbloat        BufferbloatOptions
	PublicInfo         PublicInfoOptions
	WiFi               WiFiThresholds
	Wired              WiredThresholds
	Nodes              []speed.Node
	IncludeBufferbloat bool
	Progress           func(Progress)
	Provider           Provider
	HTTPClient         *http.Client
}

type defaultProvider struct{}

func (defaultProvider) Collect(ctx context.Context) sysinfo.NetworkInfo {
	return sysinfo.Collect(ctx)
}

func (defaultProvider) ProbeGateway(ctx context.Context, timeout time.Duration, count int) speed.LatencyTarget {
	return speed.ProbeGateway(ctx, timeout, count)
}

func (defaultProvider) TCPConnections(ctx context.Context, topN int) sysinfo.ConnectionsInfo {
	return sysinfo.TCPConnections(ctx, topN)
}

func (defaultProvider) Traceroute(ctx context.Context, target string, maxHops int, timeout time.Duration) sysinfo.TracerouteResult {
	return sysinfo.Traceroute(ctx, target, maxHops, timeout)
}

func (defaultProvider) ProxyProcesses(ctx context.Context) []string {
	return sysinfo.ProxyProcesses(ctx)
}

func (defaultProvider) ListeningPorts(ctx context.Context, ports []int, timeout time.Duration) []int {
	return sysinfo.ListeningLocalPorts(ctx, ports, timeout)
}

func (defaultProvider) LookupHost(ctx context.Context, resolverAddress, domain string) ([]string, error) {
	var resolver *net.Resolver
	if resolverAddress == "" {
		resolver = net.DefaultResolver
	} else {
		addr := resolverAddress
		resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				d := net.Dialer{}
				return d.DialContext(ctx, "udp", addr)
			},
		}
	}
	ips, err := resolver.LookupHost(ctx, domain)
	if err != nil {
		return nil, err
	}
	return normalizeIPs(ips), nil
}

func normalizeIPs(ips []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		if ip == "" || seen[ip] {
			continue
		}
		seen[ip] = true
		out = append(out, ip)
	}
	sort.Strings(out)
	return out
}

func (o Options) withDefaults() Options {
	if o.Provider == nil {
		o.Provider = defaultProvider{}
	}
	if o.DNS.Timeout <= 0 {
		o.DNS.Timeout = 3 * time.Second
	}
	if o.DNS.SlowThreshold <= 0 {
		o.DNS.SlowThreshold = 500 * time.Millisecond
	}
	if len(o.DNS.DomesticDomains) == 0 && len(o.DNS.ForeignDomains) == 0 {
		o.DNS.DomesticDomains = []string{"baidu.com", "qq.com"}
		o.DNS.ForeignDomains = []string{"github.com", "cloudflare.com"}
	}
	if len(o.DNS.Resolvers) == 0 {
		o.DNS.Resolvers = []ResolverOption{
			{Name: "AliDNS", Address: "223.5.5.5:53", Region: "domestic"},
			{Name: "Cloudflare", Address: "1.1.1.1:53", Region: "foreign"},
		}
	}
	if o.Proxy.PortProbeTimeout <= 0 {
		o.Proxy.PortProbeTimeout = 150 * time.Millisecond
	}
	if o.Proxy.CommonPorts == nil {
		o.Proxy.CommonPorts = []int{1080, 7890, 7891, 8080, 8118, 8888, 10808, 10809}
	}
	if o.Connections.WarnThreshold <= 0 {
		o.Connections.WarnThreshold = 500
	}
	if o.Connections.CriticalThreshold <= 0 {
		o.Connections.CriticalThreshold = 1500
	}
	if o.Connections.TopN <= 0 {
		o.Connections.TopN = 5
	}
	if o.Route.MaxHops <= 0 {
		o.Route.MaxHops = 15
	}
	if o.Route.Timeout <= 0 {
		o.Route.Timeout = 15 * time.Second
	}
	if o.Route.HopLatencyWarn <= 0 {
		o.Route.HopLatencyWarn = 150 * time.Millisecond
	}
	if o.Route.Target == "" {
		o.Route.Target = "1.1.1.1"
	}
	if o.Bufferbloat.IdleProbes <= 0 {
		o.Bufferbloat.IdleProbes = 5
	}
	if o.Bufferbloat.LoadProbes <= 0 {
		o.Bufferbloat.LoadProbes = 5
	}
	if o.Bufferbloat.LoadDuration <= 0 {
		o.Bufferbloat.LoadDuration = 5 * time.Second
	}
	if o.Bufferbloat.Connections <= 0 {
		o.Bufferbloat.Connections = 2
	}
	if o.Bufferbloat.ModerateDeltaMs <= 0 {
		o.Bufferbloat.ModerateDeltaMs = 30
	}
	if o.Bufferbloat.SevereDeltaMs <= 0 {
		o.Bufferbloat.SevereDeltaMs = 100
	}
	if o.Bufferbloat.ChunkBytes <= 0 {
		o.Bufferbloat.ChunkBytes = 25_000_000
	}
	if o.Bufferbloat.ProbeTimeout <= 0 {
		o.Bufferbloat.ProbeTimeout = 3 * time.Second
	}
	if o.PublicInfo.URL == "" {
		o.PublicInfo.URL = "https://ipinfo.io/json"
	}
	if o.WiFi.WeakSignalDBm == 0 {
		o.WiFi.WeakSignalDBm = -75
	}
	if o.WiFi.FairSignalDBm == 0 {
		o.WiFi.FairSignalDBm = -65
	}
	if o.Wired.SlowLinkMbps <= 0 {
		o.Wired.SlowLinkMbps = 100
	}
	return o
}

func (o Options) emit(stage, status, message string) {
	if o.Progress != nil {
		o.Progress(Progress{Stage: stage, Status: status, Message: message})
	}
}
