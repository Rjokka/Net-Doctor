package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("默认配置应通过校验: %v", err)
	}
	s := cfg.Speed
	if s.Duration.Std() != 10*time.Second {
		t.Errorf("duration = %s, want 10s", s.Duration.Std())
	}
	if s.Warmup.Std() != time.Second {
		t.Errorf("warmup = %s, want 1s", s.Warmup.Std())
	}
	if s.Connections != 4 {
		t.Errorf("connections = %d, want 4", s.Connections)
	}
	if !s.SingleConnectionCompare {
		t.Error("single_connection_compare 默认应为 true")
	}
	if s.UploadEnabled {
		t.Error("upload_enabled 默认应为 false")
	}
	if !s.UseEnvProxy {
		t.Error("use_env_proxy 默认应为 true")
	}
	if len(s.Nodes) < 2 || s.Nodes[0].Name != "cloudflare" || s.Nodes[1].Name != "ovh" {
		t.Errorf("默认节点应包含 cloudflare 与 ovh 备选: %+v", s.Nodes)
	}
	if s.Nodes[0].UploadURL == "" {
		t.Error("主节点应支持上传")
	}
}

func TestDefaultReturnsFreshSlices(t *testing.T) {
	a := Default()
	b := Default()
	a.Speed.Nodes[0].Name = "mutated"
	a.Speed.Latency.CustomTargets = append(a.Speed.Latency.CustomTargets, CustomTarget{Name: "x", URL: "tcp://1.1.1.1:443"})
	if b.Speed.Nodes[0].Name != "cloudflare" {
		t.Errorf("Default() 应返回独立副本，got %q", b.Speed.Nodes[0].Name)
	}
	if len(b.Speed.Latency.CustomTargets) != 0 {
		t.Errorf("Default() 的自定义目标应为空，got %d", len(b.Speed.Latency.CustomTargets))
	}
}

func TestLoadOverridesAndKeepsDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
speed:
  duration: 2s
  connections: 2
  upload_enabled: true
  use_env_proxy: false
  latency:
    count: 3
    timeout: 500ms
    include_gateway: false
    custom_targets:
      - name: 本地 TCP
        url: tcp://127.0.0.1:443
  nodes:
    - name: local
      latency_url: http://127.0.0.1:8080/lat
      download_url: http://127.0.0.1:8080/down?bytes={bytes}
      upload_url: http://127.0.0.1:8080/up
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	s := cfg.Speed
	if s.Duration.Std() != 2*time.Second {
		t.Errorf("duration = %s, want 2s", s.Duration.Std())
	}
	if s.Connections != 2 {
		t.Errorf("connections = %d, want 2", s.Connections)
	}
	if !s.UploadEnabled {
		t.Error("upload_enabled 应被覆盖为 true")
	}
	if s.UseEnvProxy {
		t.Error("use_env_proxy 应被覆盖为 false")
	}
	if s.Warmup.Std() != DefaultWarmup {
		t.Errorf("未指定的 warmup 应保留默认值 %s，got %s", DefaultWarmup, s.Warmup.Std())
	}
	if s.ChunkSize != DefaultChunkSize {
		t.Errorf("未指定的 chunk_size 应保留默认值，got %d", s.ChunkSize)
	}
	if s.SampleInterval.Std() != DefaultSampleInterval {
		t.Errorf("未指定的 sample_interval 应保留默认值，got %s", s.SampleInterval.Std())
	}
	if s.Latency.Count != 3 {
		t.Errorf("latency.count = %d, want 3", s.Latency.Count)
	}
	if s.Latency.Timeout.Std() != 500*time.Millisecond {
		t.Errorf("latency.timeout = %s, want 500ms", s.Latency.Timeout.Std())
	}
	if s.Latency.IncludeGateway {
		t.Error("include_gateway 应被覆盖为 false")
	}
	if s.Latency.MaxConsecutiveFailures != DefaultMaxConsecutiveFailures {
		t.Errorf("未指定的 max_consecutive_failures 应保留默认值，got %d", s.Latency.MaxConsecutiveFailures)
	}
	if len(s.Latency.CustomTargets) != 1 || s.Latency.CustomTargets[0].URL != "tcp://127.0.0.1:443" {
		t.Errorf("custom_targets 解析错误: %+v", s.Latency.CustomTargets)
	}
	if len(s.Nodes) != 1 || s.Nodes[0].Name != "local" {
		t.Errorf("nodes 应被覆盖为 1 个本地节点: %+v", s.Nodes)
	}
}

func TestLoadEmptyFileUsesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.yaml")
	if err := os.WriteFile(path, []byte("# 空配置\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Speed.Duration.Std() != DefaultDuration || cfg.Speed.Connections != DefaultConnections {
		t.Errorf("空配置应保留默认值: %+v", cfg.Speed)
	}
}

func TestLoadUnknownField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(path, []byte("speed:\n  unknown_key: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "unknown_key") {
		t.Fatalf("未知字段应报错并包含字段名，got %v", err)
	}
}

func TestLoadMissingExplicitPath(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "nope.yaml"))
	if err == nil {
		t.Fatal("显式指定的配置文件不存在时应报错")
	}
}

func TestLoadInvalidDuration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(path, []byte("speed:\n  duration: forever\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load(path)
	if err == nil || !strings.Contains(err.Error(), "forever") {
		t.Fatalf("非法时长应报错，got %v", err)
	}
}

func TestValidateErrors(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(c *Config)
		wantSub string
	}{
		{"duration 为 0", func(c *Config) { c.Speed.Duration = 0 }, "speed.duration"},
		{"warmup 为负", func(c *Config) { c.Speed.Warmup = Duration(-time.Second) }, "speed.warmup"},
		{"warmup 不小于 duration", func(c *Config) { c.Speed.Warmup = Duration(10 * time.Second) }, "必须小于"},
		{"连接数为 0", func(c *Config) { c.Speed.Connections = 0 }, "speed.connections"},
		{"连接数过大", func(c *Config) { c.Speed.Connections = 65 }, "speed.connections"},
		{"chunk 过小", func(c *Config) { c.Speed.ChunkSize = 10 }, "speed.chunk_size"},
		{"上传 chunk 过大", func(c *Config) { c.Speed.UploadChunkSize = maxChunkSize + 1 }, "speed.upload_chunk_size"},
		{"采样间隔为 0", func(c *Config) { c.Speed.SampleInterval = 0 }, "speed.sample_interval"},
		{"节点超时为 0", func(c *Config) { c.Speed.NodeSelectTimeout = 0 }, "speed.node_select_timeout"},
		{"探测次数为 0", func(c *Config) { c.Speed.Latency.Count = 0 }, "speed.latency.count"},
		{"探测间隔为负", func(c *Config) { c.Speed.Latency.Interval = Duration(-time.Millisecond) }, "speed.latency.interval"},
		{"探测超时为 0", func(c *Config) { c.Speed.Latency.Timeout = 0 }, "speed.latency.timeout"},
		{"连续失败为负", func(c *Config) { c.Speed.Latency.MaxConsecutiveFailures = -1 }, "max_consecutive_failures"},
		{"无节点", func(c *Config) { c.Speed.Nodes = nil }, "至少需要配置一个测速节点"},
		{"节点名为空", func(c *Config) { c.Speed.Nodes[0].Name = " " }, "name 不能为空"},
		{"节点无 URL", func(c *Config) { c.Speed.Nodes[0] = NodeConfig{Name: "empty"} }, "至少需要配置"},
		{"节点 URL 协议错误", func(c *Config) { c.Speed.Nodes[0].DownloadURL = "ftp://example.com/x" }, "http 或 https"},
		{"节点 URL 缺少主机", func(c *Config) { c.Speed.Nodes[0].LatencyURL = "https:///x" }, "缺少主机名"},
		{"自定义目标为空", func(c *Config) {
			c.Speed.Latency.CustomTargets = []CustomTarget{{Name: "x", URL: ""}}
		}, "不能为空"},
		{"自定义目标协议错误", func(c *Config) {
			c.Speed.Latency.CustomTargets = []CustomTarget{{Name: "x", URL: "udp://1.1.1.1:53"}}
		}, "不支持的协议"},
		{"自定义 TCP 缺端口", func(c *Config) {
			c.Speed.Latency.CustomTargets = []CustomTarget{{Name: "x", URL: "tcp://1.1.1.1"}}
		}, "缺少端口"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.mutate(cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("期望校验失败，但通过了")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("错误信息 %q 应包含 %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestValidateAcceptsValidCustomTargets(t *testing.T) {
	cfg := Default()
	cfg.Speed.Latency.CustomTargets = []CustomTarget{
		{Name: "http", URL: "https://example.com/"},
		{Name: "tcp", URL: "tcp://1.1.1.1:443"},
		{Name: "icmp", URL: "icmp://1.1.1.1"},
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("合法自定义目标不应报错: %v", err)
	}
}

func TestLoadAutoDiscoversLocalConfig(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "net-doctor.yaml"), []byte("speed:\n  connections: 7\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Speed.Connections != 7 {
		t.Errorf("应自动读取当前目录 net-doctor.yaml，connections = %d, want 7", cfg.Speed.Connections)
	}
}

func TestDiagnoseConfigValidation(t *testing.T) {
	tests := []struct {
		name    string
		mutate  func(c *Config)
		wantSub string
	}{
		{"DNS 超时为 0", func(c *Config) { c.Diagnose.DNS.Timeout = 0 }, "diagnose.dns.timeout"},
		{"DNS 无域名", func(c *Config) {
			c.Diagnose.DNS.Domains.Domestic = nil
			c.Diagnose.DNS.Domains.Foreign = nil
		}, "至少需要配置一个域名"},
		{"DNS 解析器地址非法", func(c *Config) {
			c.Diagnose.DNS.PublicResolvers = []ResolverConfig{{Name: "x", Address: "1.1.1.1"}}
		}, "host:port"},
		{"代理端口非法", func(c *Config) { c.Diagnose.Proxy.CommonPorts = []int{70000} }, "非法端口"},
		{"连接阈值倒置", func(c *Config) {
			c.Diagnose.Connections.WarnThreshold = 1000
			c.Diagnose.Connections.CriticalThreshold = 500
		}, "critical_threshold"},
		{"traceroute 跳数过大", func(c *Config) { c.Diagnose.Route.TracerouteMaxHops = 100 }, "traceroute_max_hops"},
		{"Bufferbloat 连接数为 0", func(c *Config) { c.Diagnose.Bufferbloat.Connections = 0 }, "bufferbloat.connections"},
		{"Wi-Fi 阈值倒置", func(c *Config) {
			c.Diagnose.WiFi.WeakSignalDBm = -60
			c.Diagnose.WiFi.FairSignalDBm = -70
		}, "weak_signal_dbm"},
		{"公网信息 URL 非法", func(c *Config) {
			c.Diagnose.PublicInfo.Enabled = true
			c.Diagnose.PublicInfo.URL = "ftp://x"
		}, "public_info.url"},
		{"server 端口非法", func(c *Config) { c.Server.Port = 0 }, "server.port"},
		{"web 端口非法", func(c *Config) { c.Web.Port = 70000 }, "web.port"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Default()
			tc.mutate(cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatal("期望校验失败")
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Errorf("错误信息 %q 应包含 %q", err.Error(), tc.wantSub)
			}
		})
	}
}

func TestDurationYAML(t *testing.T) {
	d := Duration(1500 * time.Millisecond)
	out, err := d.MarshalYAML()
	if err != nil {
		t.Fatal(err)
	}
	if out != "1.5s" {
		t.Errorf("MarshalYAML = %v, want 1.5s", out)
	}
	if d.String() != "1.5s" || d.Std() != 1500*time.Millisecond {
		t.Errorf("Duration 转换异常: %s / %s", d.String(), d.Std())
	}
}
