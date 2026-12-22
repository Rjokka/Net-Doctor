// Package config 负责 NetDoctor 的默认配置、YAML 加载与校验。
package config

import (
	"errors"
	"fmt"
	"io"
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
	Speed SpeedConfig `yaml:"speed"`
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
	Name string `yaml:"name"`
	URL  string `yaml:"url"`
}

// NodeConfig 描述一个测速节点。列表顺序即主节点到备选节点的优先级。
type NodeConfig struct {
	Name        string `yaml:"name"`
	LatencyURL  string `yaml:"latency_url"`
	DownloadURL string `yaml:"download_url"`
	UploadURL   string `yaml:"upload_url"`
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
	return c.Speed.Validate()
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
