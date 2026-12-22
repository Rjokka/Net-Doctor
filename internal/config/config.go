// Package config 负责 NetDoctor 的默认配置、YAML 加载与校验。
package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration 是支持 YAML 字符串形式（如 "10s"）的 time.Duration。
type Duration time.Duration

// Std 返回标准库 time.Duration。
func (d Duration) Std() time.Duration { return time.Duration(d) }

// String 返回可读的时长字符串。
func (d Duration) String() string { return time.Duration(d).String() }

// UnmarshalYAML 解析形如 "10s"、"250ms" 的时长。
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	var s string
	if err := node.Decode(&s); err != nil {
		return fmt.Errorf("时长必须是字符串（如 \"10s\"）: %w", err)
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil {
		return fmt.Errorf("无效的时长 %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// MarshalYAML 以字符串形式输出时长。
func (d Duration) MarshalYAML() (any, error) {
	return time.Duration(d).String(), nil
}

// Config 是 NetDoctor 的顶层配置。
type Config struct {
	Speed    SpeedConfig    `yaml:"speed"`
	Diagnose DiagnoseConfig `yaml:"diagnose"`
	Server   ServerConfig   `yaml:"server"`
	Web      WebConfig      `yaml:"web"`
	Store    StoreConfig    `yaml:"store"`
	Check    CheckConfig    `yaml:"check"`
}

// DiagnoseConfig 是诊断相关配置。
type DiagnoseConfig struct {
	DNS         DNSConfig         `yaml:"dns"`
	Proxy       ProxyConfig       `yaml:"proxy"`
	Connections ConnectionsConfig `yaml:"connections"`
	Route       RouteConfig       `yaml:"route"`
	Bufferbloat BufferbloatConfig `yaml:"bufferbloat"`
	PublicInfo  PublicInfoConfig  `yaml:"public_info"`
	WiFi        WiFiThresholds    `yaml:"wifi"`
	Wired       WiredThresholds   `yaml:"wired"`
}

// DNSConfig 是 DNS 对比诊断配置。
type DNSConfig struct {
	Timeout         Duration         `yaml:"timeout"`
	SlowThreshold   Duration         `yaml:"slow_threshold"`
	Domains         DomainsConfig    `yaml:"domains"`
	PublicResolvers []ResolverConfig `yaml:"public_resolvers"`
}

// DomainsConfig 分组配置对比解析的域名。
type DomainsConfig struct {
	Domestic []string `yaml:"domestic"`
	Foreign  []string `yaml:"foreign"`
}

// ResolverConfig 描述一个公共 DNS 解析器。
type ResolverConfig struct {
	Name    string `yaml:"name"`
	Address string `yaml:"address"` // host:port
	Region  string `yaml:"region"`  // domestic | foreign
}

// ProxyConfig 是代理/VPN 只读检测配置。
type ProxyConfig struct {
	CommonPorts      []int    `yaml:"common_ports"`
	PortProbeTimeout Duration `yaml:"port_probe_timeout"`
	DetectProcesses  bool     `yaml:"detect_processes"`
}

// ConnectionsConfig 是 TCP 连接数诊断配置。
type ConnectionsConfig struct {
	WarnThreshold     int `yaml:"warn_threshold"`
	CriticalThreshold int `yaml:"critical_threshold"`
	TopN              int `yaml:"top_n"`
}

// RouteConfig 是路由与简化 traceroute 配置。
type RouteConfig struct {
	TracerouteMaxHops int      `yaml:"traceroute_max_hops"`
	TracerouteTimeout Duration `yaml:"traceroute_timeout"`
	HopLatencyWarn    Duration `yaml:"hop_latency_warn"`
	Target            string   `yaml:"target"`
}

// BufferbloatConfig 是 Bufferbloat 测量配置。
type BufferbloatConfig struct {
	IdleProbes      int      `yaml:"idle_probes"`
	LoadProbes      int      `yaml:"load_probes"`
	LoadDuration    Duration `yaml:"load_duration"`
	Connections     int      `yaml:"connections"`
	ModerateDeltaMs int      `yaml:"moderate_delta_ms"`
	SevereDeltaMs   int      `yaml:"severe_delta_ms"`
}

// PublicInfoConfig 是公网信息查询配置（默认关闭）。
type PublicInfoConfig struct {
	Enabled bool   `yaml:"enabled"`
	URL     string `yaml:"url"`
}

// WiFiThresholds 是 Wi-Fi 信号阈值（dBm）。
type WiFiThresholds struct {
	WeakSignalDBm int `yaml:"weak_signal_dbm"`
	FairSignalDBm int `yaml:"fair_signal_dbm"`
}

// WiredThresholds 是有线链路阈值。
type WiredThresholds struct {
	SlowLinkMbps int `yaml:"slow_link_mbps"`
}

// ServerConfig 是自建测速服务端配置。
type ServerConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

// WebConfig 是本地 Web 服务配置。
type WebConfig struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`
}

// StoreConfig 是历史存储配置。
type StoreConfig struct {
	Dir string `yaml:"dir"`
}

// CheckConfig 是一键体检配置。
type CheckConfig struct {
	SaveHistory bool `yaml:"save_history"`
}

// SpeedConfig 是测速引擎配置。
type SpeedConfig struct {
	Duration                Duration      `yaml:"duration"`
	Warmup                  Duration      `yaml:"warmup"`
	Connections             int           `yaml:"connections"`
	SingleConnectionCompare bool          `yaml:"single_connection_compare"`
	UploadEnabled           bool          `yaml:"upload_enabled"`
	UseEnvProxy             bool          `yaml:"use_env_proxy"`
	ChunkSize               int           `yaml:"chunk_size"`
	UploadChunkSize         int           `yaml:"upload_chunk_size"`
	SampleInterval          Duration      `yaml:"sample_interval"`
	NodeSelectTimeout       Duration      `yaml:"node_select_timeout"`
	Latency                 LatencyConfig `yaml:"latency"`
	Nodes                   []NodeConfig  `yaml:"nodes"`
}

// LatencyConfig 是延迟/抖动/丢包探测配置。
type LatencyConfig struct {
	Count                  int            `yaml:"count"`
	Interval               Duration       `yaml:"interval"`
	Timeout                Duration       `yaml:"timeout"`
	MaxConsecutiveFailures int            `yaml:"max_consecutive_failures"`
	IncludeGateway         bool           `yaml:"include_gateway"`
	CustomTargets          []CustomTarget `yaml:"custom_targets"`
}

// CustomTarget 是用户自定义的延迟探测目标。
type CustomTarget struct {
	Name string `yaml:"name" json:"name"`
	URL  string `yaml:"url" json:"url"`
}

// NodeConfig 描述一个测速节点。列表顺序即主节点到备选节点的优先级。
type NodeConfig struct {
	Name        string `yaml:"name" json:"name"`
	LatencyURL  string `yaml:"latency_url" json:"latency_url"`
	DownloadURL string `yaml:"download_url" json:"download_url"`
	UploadURL   string `yaml:"upload_url" json:"upload_url"`
}

const (
	// DefaultDuration 是默认稳态测量时长。
	DefaultDuration = 10 * time.Second
	// DefaultWarmup 是默认预热时长（预热期间字节丢弃）。
	DefaultWarmup = 1 * time.Second
	// DefaultConnections 是默认并行连接数。
	DefaultConnections = 4
	// DefaultChunkSize 是单次下载请求的默认字节数（25 MB）。
	DefaultChunkSize = 25_000_000
	// DefaultUploadChunkSize 是单次上传请求的默认字节数（8 MiB）。
	DefaultUploadChunkSize = 8 * 1024 * 1024
	// DefaultSampleInterval 是速率曲线默认采样间隔。
	DefaultSampleInterval = 250 * time.Millisecond
	// DefaultNodeSelectTimeout 是节点健康检查默认超时。
	DefaultNodeSelectTimeout = 5 * time.Second
	// DefaultLatencyCount 是每个目标默认探测次数。
	DefaultLatencyCount = 10
	// DefaultLatencyInterval 是默认探测间隔。
	DefaultLatencyInterval = 200 * time.Millisecond
	// DefaultLatencyTimeout 是单次探测默认超时。
	DefaultLatencyTimeout = 3 * time.Second
	// DefaultMaxConsecutiveFailures 是单目标连续失败多少次后提前终止。
	DefaultMaxConsecutiveFailures = 3

	maxConnections  = 64
	minChunkSize    = 1024
	maxChunkSize    = 1 << 30
	maxLatencyCount = 1000
)

// Default 返回内置默认配置（每次返回新的切片副本）。
func Default() *Config {
	return &Config{
		Speed: SpeedConfig{
			Duration:                Duration(DefaultDuration),
			Warmup:                  Duration(DefaultWarmup),
			Connections:             DefaultConnections,
			SingleConnectionCompare: true,
			UploadEnabled:           false,
			UseEnvProxy:             true,
			ChunkSize:               DefaultChunkSize,
			UploadChunkSize:         DefaultUploadChunkSize,
			SampleInterval:          Duration(DefaultSampleInterval),
			NodeSelectTimeout:       Duration(DefaultNodeSelectTimeout),
			Latency: LatencyConfig{
				Count:                  DefaultLatencyCount,
				Interval:               Duration(DefaultLatencyInterval),
				Timeout:                Duration(DefaultLatencyTimeout),
				MaxConsecutiveFailures: DefaultMaxConsecutiveFailures,
				IncludeGateway:         true,
			},
			Nodes: DefaultNodes(),
		},
		Diagnose: DiagnoseConfig{
			DNS: DNSConfig{
				Timeout:       Duration(3 * time.Second),
				SlowThreshold: Duration(500 * time.Millisecond),
				Domains: DomainsConfig{
					Domestic: []string{"baidu.com", "qq.com", "taobao.com"},
					Foreign:  []string{"github.com", "cloudflare.com", "google.com"},
				},
				PublicResolvers: []ResolverConfig{
					{Name: "AliDNS", Address: "223.5.5.5:53", Region: "domestic"},
					{Name: "DNSPod", Address: "119.29.29.29:53", Region: "domestic"},
					{Name: "Cloudflare", Address: "1.1.1.1:53", Region: "foreign"},
					{Name: "Google", Address: "8.8.8.8:53", Region: "foreign"},
					{Name: "Quad9", Address: "9.9.9.9:53", Region: "foreign"},
				},
			},
			Proxy: ProxyConfig{
				CommonPorts:      []int{1080, 1081, 7890, 7891, 8080, 8118, 8888, 9050, 10808, 10809},
				PortProbeTimeout: Duration(150 * time.Millisecond),
				DetectProcesses:  true,
			},
			Connections: ConnectionsConfig{
				WarnThreshold:     500,
				CriticalThreshold: 1500,
				TopN:              5,
			},
			Route: RouteConfig{
				TracerouteMaxHops: 15,
				TracerouteTimeout: Duration(15 * time.Second),
				HopLatencyWarn:    Duration(150 * time.Millisecond),
				Target:            "1.1.1.1",
			},
			Bufferbloat: BufferbloatConfig{
				IdleProbes:      5,
				LoadProbes:      5,
				LoadDuration:    Duration(5 * time.Second),
				Connections:     2,
				ModerateDeltaMs: 30,
				SevereDeltaMs:   100,
			},
			PublicInfo: PublicInfoConfig{
				Enabled: false,
				URL:     "https://ipinfo.io/json",
			},
			WiFi: WiFiThresholds{
				WeakSignalDBm: -75,
				FairSignalDBm: -65,
			},
			Wired: WiredThresholds{
				SlowLinkMbps: 100,
			},
		},
		Server: ServerConfig{Host: "0.0.0.0", Port: 7789},
		Web:    WebConfig{Host: "127.0.0.1", Port: 7788},
		Check:  CheckConfig{SaveHistory: true},
	}
}

// DefaultNodes 返回默认测速节点：Cloudflare 为主节点，OVH 为备选节点。
func DefaultNodes() []NodeConfig {
	return []NodeConfig{
		{
			Name:        "cloudflare",
			LatencyURL:  "https://speed.cloudflare.com/__down?bytes=0",
			DownloadURL: "https://speed.cloudflare.com/__down?bytes={bytes}",
			UploadURL:   "https://speed.cloudflare.com/__up",
		},
		{
			Name:        "ovh",
			LatencyURL:  "https://proof.ovh.net/",
			DownloadURL: "https://proof.ovh.net/files/10Mb.dat",
		},
	}
}

// Load 加载配置文件。path 为空时按约定顺序查找；未找到任何配置文件时返回默认配置。
func Load(path string) (*Config, error) {
	cfg := Default()
	resolved, err := resolvePath(path)
	if err != nil {
		return nil, err
	}
	if resolved != "" {
		f, err := os.Open(resolved)
		if err != nil {
			return nil, fmt.Errorf("打开配置文件 %s 失败: %w", resolved, err)
		}
		defer f.Close()

		dec := yaml.NewDecoder(f)
		dec.KnownFields(true)
		if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("解析配置文件 %s 失败: %w", resolved, err)
		}
	}
	if err := cfg.Validate(); err != nil {
		if resolved != "" {
			return nil, fmt.Errorf("配置文件 %s 校验失败: %w", resolved, err)
		}
		return nil, fmt.Errorf("默认配置校验失败: %w", err)
	}
	return cfg, nil
}

// resolvePath 返回实际使用的配置文件路径；空字符串表示使用内置默认配置。
func resolvePath(path string) (string, error) {
	if path != "" {
		info, err := os.Stat(path)
		if err != nil {
			return "", fmt.Errorf("配置文件不可用 %s: %w", path, err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("配置文件路径 %s 是目录", path)
		}
		return path, nil
	}

	candidates := []string{"net-doctor.yaml", "net-doctor.yml"}
	if dir, err := os.UserConfigDir(); err == nil {
		candidates = append(candidates, filepath.Join(dir, "net-doctor", "config.yaml"))
	}
	for _, candidate := range candidates {
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", nil
}

// Validate 校验配置的合法性。
func (c *Config) Validate() error {
	if c == nil {
		return errors.New("配置为空")
	}
	return errors.Join(c.Speed.Validate(), c.Diagnose.Validate(), c.Server.Validate(), c.Web.Validate())
}

// Validate 校验诊断配置。
func (d *DiagnoseConfig) Validate() error {
	var errs []error
	if d.DNS.Timeout.Std() <= 0 {
		errs = append(errs, errors.New("diagnose.dns.timeout 必须大于 0"))
	}
	if d.DNS.SlowThreshold.Std() <= 0 {
		errs = append(errs, errors.New("diagnose.dns.slow_threshold 必须大于 0"))
	}
	if len(d.DNS.Domains.Domestic) == 0 && len(d.DNS.Domains.Foreign) == 0 {
		errs = append(errs, errors.New("diagnose.dns.domains 至少需要配置一个域名"))
	}
	for i, r := range d.DNS.PublicResolvers {
		if strings.TrimSpace(r.Name) == "" {
			errs = append(errs, fmt.Errorf("diagnose.dns.public_resolvers[%d].name 不能为空", i))
		}
		if _, _, err := net.SplitHostPort(r.Address); err != nil {
			errs = append(errs, fmt.Errorf("diagnose.dns.public_resolvers[%d].address 必须是 host:port: %w", i, err))
		}
	}
	if d.Proxy.PortProbeTimeout.Std() <= 0 {
		errs = append(errs, errors.New("diagnose.proxy.port_probe_timeout 必须大于 0"))
	}
	for _, p := range d.Proxy.CommonPorts {
		if p < 1 || p > 65535 {
			errs = append(errs, fmt.Errorf("diagnose.proxy.common_ports 含非法端口 %d", p))
		}
	}
	if d.Connections.WarnThreshold <= 0 {
		errs = append(errs, errors.New("diagnose.connections.warn_threshold 必须大于 0"))
	}
	if d.Connections.CriticalThreshold < d.Connections.WarnThreshold {
		errs = append(errs, errors.New("diagnose.connections.critical_threshold 不能小于 warn_threshold"))
	}
	if d.Connections.TopN < 1 || d.Connections.TopN > 50 {
		errs = append(errs, errors.New("diagnose.connections.top_n 必须在 1–50 之间"))
	}
	if d.Route.TracerouteMaxHops < 1 || d.Route.TracerouteMaxHops > 64 {
		errs = append(errs, errors.New("diagnose.route.traceroute_max_hops 必须在 1–64 之间"))
	}
	if d.Route.TracerouteTimeout.Std() <= 0 {
		errs = append(errs, errors.New("diagnose.route.traceroute_timeout 必须大于 0"))
	}
	if d.Route.HopLatencyWarn.Std() <= 0 {
		errs = append(errs, errors.New("diagnose.route.hop_latency_warn 必须大于 0"))
	}
	if strings.TrimSpace(d.Route.Target) == "" {
		errs = append(errs, errors.New("diagnose.route.target 不能为空"))
	}
	if d.Bufferbloat.IdleProbes < 1 || d.Bufferbloat.LoadProbes < 1 {
		errs = append(errs, errors.New("diagnose.bufferbloat 探测次数必须大于 0"))
	}
	if d.Bufferbloat.LoadDuration.Std() <= 0 {
		errs = append(errs, errors.New("diagnose.bufferbloat.load_duration 必须大于 0"))
	}
	if d.Bufferbloat.Connections < 1 || d.Bufferbloat.Connections > maxConnections {
		errs = append(errs, fmt.Errorf("diagnose.bufferbloat.connections 必须在 1–%d 之间", maxConnections))
	}
	if d.Bufferbloat.SevereDeltaMs < d.Bufferbloat.ModerateDeltaMs {
		errs = append(errs, errors.New("diagnose.bufferbloat.severe_delta_ms 不能小于 moderate_delta_ms"))
	}
	if d.PublicInfo.Enabled {
		if err := validateHTTPURL(d.PublicInfo.URL); err != nil {
			errs = append(errs, fmt.Errorf("diagnose.public_info.url: %w", err))
		}
	}
	if d.WiFi.WeakSignalDBm >= d.WiFi.FairSignalDBm {
		errs = append(errs, errors.New("diagnose.wifi.weak_signal_dbm 必须小于 fair_signal_dbm"))
	}
	if d.Wired.SlowLinkMbps <= 0 {
		errs = append(errs, errors.New("diagnose.wired.slow_link_mbps 必须大于 0"))
	}
	return errors.Join(errs...)
}

// Validate 校验测速服务端配置。
func (s *ServerConfig) Validate() error {
	if strings.TrimSpace(s.Host) == "" {
		return errors.New("server.host 不能为空")
	}
	if s.Port < 1 || s.Port > 65535 {
		return fmt.Errorf("server.port 必须在 1–65535 之间，当前为 %d", s.Port)
	}
	return nil
}

// Validate 校验 Web 服务配置。
func (w *WebConfig) Validate() error {
	if strings.TrimSpace(w.Host) == "" {
		return errors.New("web.host 不能为空")
	}
	if w.Port < 1 || w.Port > 65535 {
		return fmt.Errorf("web.port 必须在 1–65535 之间，当前为 %d", w.Port)
	}
	return nil
}

// Validate 校验测速配置。
func (s *SpeedConfig) Validate() error {
	var errs []error
	duration := s.Duration.Std()
	warmup := s.Warmup.Std()

	if duration <= 0 {
		errs = append(errs, fmt.Errorf("speed.duration 必须大于 0，当前为 %s", duration))
	}
	if warmup < 0 {
		errs = append(errs, fmt.Errorf("speed.warmup 不能为负数，当前为 %s", warmup))
	}
	if duration > 0 && warmup >= duration {
		errs = append(errs, fmt.Errorf("speed.warmup（%s）必须小于 speed.duration（%s）", warmup, duration))
	}
	if s.Connections < 1 || s.Connections > maxConnections {
		errs = append(errs, fmt.Errorf("speed.connections 必须在 1–%d 之间，当前为 %d", maxConnections, s.Connections))
	}
	if s.ChunkSize < minChunkSize || s.ChunkSize > maxChunkSize {
		errs = append(errs, fmt.Errorf("speed.chunk_size 必须在 %d–%d 字节之间，当前为 %d", minChunkSize, maxChunkSize, s.ChunkSize))
	}
	if s.UploadChunkSize < minChunkSize || s.UploadChunkSize > maxChunkSize {
		errs = append(errs, fmt.Errorf("speed.upload_chunk_size 必须在 %d–%d 字节之间，当前为 %d", minChunkSize, maxChunkSize, s.UploadChunkSize))
	}
	if s.SampleInterval.Std() <= 0 {
		errs = append(errs, fmt.Errorf("speed.sample_interval 必须大于 0，当前为 %s", s.SampleInterval.Std()))
	}
	if s.NodeSelectTimeout.Std() <= 0 {
		errs = append(errs, fmt.Errorf("speed.node_select_timeout 必须大于 0，当前为 %s", s.NodeSelectTimeout.Std()))
	}

	lat := s.Latency
	if lat.Count < 1 || lat.Count > maxLatencyCount {
		errs = append(errs, fmt.Errorf("speed.latency.count 必须在 1–%d 之间，当前为 %d", maxLatencyCount, lat.Count))
	}
	if lat.Interval.Std() < 0 {
		errs = append(errs, fmt.Errorf("speed.latency.interval 不能为负数，当前为 %s", lat.Interval.Std()))
	}
	if lat.Timeout.Std() <= 0 {
		errs = append(errs, fmt.Errorf("speed.latency.timeout 必须大于 0，当前为 %s", lat.Timeout.Std()))
	}
	if lat.MaxConsecutiveFailures < 0 {
		errs = append(errs, fmt.Errorf("speed.latency.max_consecutive_failures 不能为负数，当前为 %d", lat.MaxConsecutiveFailures))
	}
	for i, target := range lat.CustomTargets {
		if err := validateTargetURL(target.URL); err != nil {
			errs = append(errs, fmt.Errorf("speed.latency.custom_targets[%d]: %w", i, err))
		}
	}

	if len(s.Nodes) == 0 {
		errs = append(errs, errors.New("speed.nodes 至少需要配置一个测速节点"))
	}
	for i, node := range s.Nodes {
		if strings.TrimSpace(node.Name) == "" {
			errs = append(errs, fmt.Errorf("speed.nodes[%d].name 不能为空", i))
		}
		if node.LatencyURL == "" && node.DownloadURL == "" && node.UploadURL == "" {
			errs = append(errs, fmt.Errorf("speed.nodes[%d] 至少需要配置 latency_url、download_url 或 upload_url 之一", i))
		}
		for field, raw := range map[string]string{
			"latency_url":  node.LatencyURL,
			"download_url": node.DownloadURL,
			"upload_url":   node.UploadURL,
		} {
			if raw == "" {
				continue
			}
			if err := validateHTTPURL(strings.ReplaceAll(raw, "{bytes}", "0")); err != nil {
				errs = append(errs, fmt.Errorf("speed.nodes[%d].%s: %w", i, field, err))
			}
		}
	}
	return errors.Join(errs...)
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("无效的 URL %q: %w", raw, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("URL %q 必须使用 http 或 https 协议", raw)
	}
	if u.Host == "" {
		return fmt.Errorf("URL %q 缺少主机名", raw)
	}
	return nil
}

func validateTargetURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return errors.New("目标 URL 不能为空")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("无效的目标 %q: %w", raw, err)
	}
	switch u.Scheme {
	case "http", "https":
		if u.Host == "" {
			return fmt.Errorf("目标 %q 缺少主机名", raw)
		}
	case "tcp":
		if u.Host == "" {
			return fmt.Errorf("目标 %q 缺少 host:port", raw)
		}
		if u.Port() == "" {
			return fmt.Errorf("目标 %q 缺少端口", raw)
		}
	case "icmp":
		if u.Hostname() == "" {
			return fmt.Errorf("目标 %q 缺少主机名", raw)
		}
	default:
		return fmt.Errorf("目标 %q 使用了不支持的协议 %q（支持 http/https/tcp/icmp）", raw, u.Scheme)
	}
	return nil
}
