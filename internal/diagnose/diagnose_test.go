package diagnose

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Rjokka/Net-Doctor/internal/speed"
	"github.com/Rjokka/Net-Doctor/internal/sysinfo"
)

type lookupReply struct {
	ips   []string
	err   error
	delay time.Duration
}

type fakeProvider struct {
	netInfo    sysinfo.NetworkInfo
	gateway    speed.LatencyTarget
	conns      sysinfo.ConnectionsInfo
	traceroute sysinfo.TracerouteResult
	processes  []string
	ports      []int
	lookups    map[string]lookupReply
	mu         sync.Mutex
}

func (f *fakeProvider) Collect(ctx context.Context) sysinfo.NetworkInfo { return f.netInfo }

func (f *fakeProvider) ProbeGateway(ctx context.Context, timeout time.Duration, count int) speed.LatencyTarget {
	return f.gateway
}

func (f *fakeProvider) TCPConnections(ctx context.Context, topN int) sysinfo.ConnectionsInfo {
	return f.conns
}

func (f *fakeProvider) Traceroute(ctx context.Context, target string, maxHops int, timeout time.Duration) sysinfo.TracerouteResult {
	res := f.traceroute
	res.Target = target
	return res
}

func (f *fakeProvider) ProxyProcesses(ctx context.Context) []string { return f.processes }

func (f *fakeProvider) ListeningPorts(ctx context.Context, ports []int, timeout time.Duration) []int {
	return f.ports
}

func (f *fakeProvider) LookupHost(ctx context.Context, resolverAddress, domain string) ([]string, error) {
	key := resolverAddress + "|" + domain
	f.mu.Lock()
	reply, ok := f.lookups[key]
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("no such host")
	}
	if reply.delay > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(reply.delay):
		}
	}
	return reply.ips, reply.err
}

func findCheck(t *testing.T, checks []CheckResult, id string) CheckResult {
	t.Helper()
	for _, c := range checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("未找到检查项 %q", id)
	return CheckResult{}
}

func TestRunWithFakeProvider(t *testing.T) {
	wifi := &sysinfo.WirelessInfo{SSID: "Home", SignalDBm: -80, SignalPct: 40, LinkSpeedMbps: 72, Band: "2.4GHz", Standard: "Wi-Fi 4"}
	provider := &fakeProvider{
		netInfo: sysinfo.NetworkInfo{
			Interfaces: []sysinfo.InterfaceInfo{
				{Name: "eth0", Type: "ethernet", Up: true, SpeedMbps: 100, IPv4: []string{"192.168.1.10"}},
				{Name: "wlan0", Type: "wifi", Up: true, IPv4: []string{"192.168.1.11"}, Wireless: wifi},
				{Name: "tun0", Type: "tun", Up: true, IsTUN: true, IsVirtual: true, IPv4: []string{"10.8.0.2"}},
			},
			Gateway: "192.168.1.1",
			DNS:     sysinfo.DNSInfo{Servers: []string{"192.168.1.1"}, Source: "test"},
			Proxy: sysinfo.ProxyInfo{
				Env:    []sysinfo.EnvProxy{{Name: "HTTPS_PROXY", Value: "http://***:***@127.0.0.1:7890"}},
				Source: "test",
			},
		},
		gateway: speed.LatencyTarget{Address: "192.168.1.1", Method: speed.MethodTCP, Sent: 3, Received: 3, AvgMs: 2.5, MinMs: 2, P95Ms: 3, JitterMs: 0.5},
		conns: sysinfo.ConnectionsInfo{
			Total:  600,
			States: map[string]int{"ESTABLISHED": 300, "TIME_WAIT": 300},
			Top:    []sysinfo.ProcessConnections{{Name: "chrome", PID: 123, Count: 200}},
		},
		traceroute: sysinfo.TracerouteResult{
			Hops: []sysinfo.TracerouteHop{
				{Hop: 1, Address: "192.168.1.1", RTTMs: []float64{2}},
				{Hop: 2, Timeout: true},
				{Hop: 3, Address: "203.0.113.1", RTTMs: []float64{200}},
			},
			Method: "traceroute-udp",
		},
		processes: []string{"clash"},
		ports:     []int{7890},
		lookups: map[string]lookupReply{
			"|baidu.com":              {ips: []string{"1.2.3.4"}},
			"223.5.5.5:53|baidu.com":  {ips: []string{"1.2.3.4"}},
			"1.1.1.1:53|baidu.com":    {ips: []string{"5.6.7.8"}},
			"|qq.com":                 {ips: []string{"9.9.9.9"}},
			"223.5.5.5:53|qq.com":     {err: errors.New("timeout")},
			"1.1.1.1:53|qq.com":       {ips: []string{"9.9.9.9"}},
			"|github.com":             {ips: []string{"140.82.112.3"}, delay: 30 * time.Millisecond},
			"223.5.5.5:53|github.com": {ips: []string{"140.82.112.3"}},
			"1.1.1.1:53|github.com":   {ips: []string{"140.82.112.3"}},
		},
	}
	var progress []Progress
	opts := Options{
		DNS: DNSOptions{
			Timeout:         500 * time.Millisecond,
			SlowThreshold:   10 * time.Millisecond,
			DomesticDomains: []string{"baidu.com", "qq.com"},
			ForeignDomains:  []string{"github.com"},
			Resolvers: []ResolverOption{
				{Name: "AliDNS", Address: "223.5.5.5:53", Region: "domestic"},
				{Name: "Cloudflare", Address: "1.1.1.1:53", Region: "foreign"},
			},
		},
		Proxy:       ProxyOptions{CommonPorts: []int{7890}, PortProbeTimeout: 10 * time.Millisecond, DetectProcesses: true},
		Connections: ConnectionsOptions{WarnThreshold: 500, CriticalThreshold: 1500, TopN: 2},
		Route:       RouteOptions{MaxHops: 5, Timeout: 100 * time.Millisecond, HopLatencyWarn: 150 * time.Millisecond, Target: "1.1.1.1"},
		WiFi:        WiFiThresholds{WeakSignalDBm: -75, FairSignalDBm: -65},
		Wired:       WiredThresholds{SlowLinkMbps: 100},
		Provider:    provider,
		Progress:    func(p Progress) { progress = append(progress, p) },
	}
	res := Run(context.Background(), opts)

	if len(res.Checks) != 9 {
		t.Fatalf("检查项数量 = %d, want 9: %+v", len(res.Checks), res.Checks)
	}
	if len(progress) == 0 {
		t.Error("应产生进度事件")
	}
	stages := map[string]bool{}
	for _, p := range progress {
		stages[p.Stage] = true
	}
	for _, want := range []string{"connectivity", "dns", "proxy"} {
		if !stages[want] {
			t.Errorf("缺少进度阶段 %q", want)
		}
	}

	if res.Local == nil || res.Local.PrimaryInterface == nil || res.Local.PrimaryInterface.Name != "eth0" {
		t.Errorf("主接口选择异常: %+v", res.Local)
	}
	if res.Local == nil || !res.Local.Wired100M || res.Local.WiFi == nil || res.Local.WiFi.SignalDBm != -80 {
		t.Errorf("本地链路识别异常: %+v", res.Local)
	}
	localCheck := findCheck(t, res.Checks, "local_link")
	if localCheck.Status != "ok" || localCheck.Severity != "info" {
		t.Errorf("local_link = %+v", localCheck)
	}
	if wifiCheck := findCheck(t, res.Checks, "wifi"); wifiCheck.Status != "fail" {
		t.Errorf("wifi 检查应失败: %+v", wifiCheck)
	}
	if wired := findCheck(t, res.Checks, "wired_100m"); wired.Status != "warn" {
		t.Errorf("wired_100m 应警告: %+v", wired)
	}
	if v := findCheck(t, res.Checks, "virtual_interfaces"); v.Status != "warn" {
		t.Errorf("virtual_interfaces 应警告: %+v", v)
	}
	if c := findCheck(t, res.Checks, "connections"); c.Status != "warn" {
		t.Errorf("connections 应警告: %+v", c)
	}
	routeCheck := findCheck(t, res.Checks, "route")
	if routeCheck.Status != "warn" || res.Route == nil || res.Route.FirstHighLatencyHop == nil || res.Route.FirstHighLatencyHop.Hop != 3 {
		t.Errorf("route 检查异常: check=%+v route=%+v", routeCheck, res.Route)
	}
	if res.Route.FirstTimeoutHop == nil || res.Route.FirstTimeoutHop.Hop != 2 {
		t.Errorf("首个超时跳应为 2: %+v", res.Route)
	}
	if res.DNS == nil || res.DNS.Failed < 1 || res.DNS.Slow < 1 || res.DNS.Inconsistent < 1 {
		t.Errorf("DNS 统计异常: %+v", res.DNS)
	}
	if dnsCheck := findCheck(t, res.Checks, "dns"); dnsCheck.Status != "warn" {
		t.Errorf("dns 检查应警告: %+v", dnsCheck)
	}
	if res.Proxy == nil || !res.Proxy.Detected || len(res.Proxy.TUNInterfaces) != 1 || len(res.Proxy.ListeningPorts) != 1 {
		t.Errorf("代理检测异常: %+v", res.Proxy)
	}
	if p := findCheck(t, res.Checks, "proxy"); p.Status != "warn" || p.Severity != "info" {
		t.Errorf("proxy 检查异常: %+v", p)
	}
	if pub := findCheck(t, res.Checks, "public_info"); pub.Status != "skip" {
		t.Errorf("public_info 默认应跳过: %+v", pub)
	}
}

func TestRunLocalNoInterface(t *testing.T) {
	provider := &fakeProvider{
		netInfo: sysinfo.NetworkInfo{
			DNS:   sysinfo.DNSInfo{},
			Proxy: sysinfo.ProxyInfo{},
		},
		lookups: map[string]lookupReply{},
	}
	opts := Options{
		DNS:      DNSOptions{Timeout: 50 * time.Millisecond, SlowThreshold: 10 * time.Millisecond},
		Provider: provider,
	}
	res := Run(context.Background(), opts)
	local := findCheck(t, res.Checks, "local_link")
	if local.Status != "fail" || local.Severity != "critical" {
		t.Errorf("无接口应失败: %+v", local)
	}
	if res.Local.PrimaryInterface != nil {
		t.Errorf("主接口应为 nil: %+v", res.Local.PrimaryInterface)
	}
	if wifi := findCheck(t, res.Checks, "wifi"); wifi.Status != "skip" {
		t.Errorf("无 Wi-Fi 应跳过: %+v", wifi)
	}
	if dns := findCheck(t, res.Checks, "dns"); dns.Status != "fail" {
		t.Errorf("所有 DNS 失败应标为 fail: %+v", dns)
	}
}

func TestRouteICMPBlocked(t *testing.T) {
	provider := &fakeProvider{
		netInfo: sysinfo.NetworkInfo{Gateway: "192.168.1.1"},
		traceroute: sysinfo.TracerouteResult{
			Hops: []sysinfo.TracerouteHop{{Hop: 1, Timeout: true}, {Hop: 2, Timeout: true}},
		},
		lookups: map[string]lookupReply{},
	}
	opts := Options{
		Route:    RouteOptions{Target: "1.1.1.1", MaxHops: 3, Timeout: time.Second, HopLatencyWarn: 100 * time.Millisecond},
		Provider: provider,
		DNS:      DNSOptions{Timeout: 50 * time.Millisecond, SlowThreshold: 10 * time.Millisecond},
	}
	res := Run(context.Background(), opts)
	if res.Route == nil || !res.Route.ICMPBlocked {
		t.Errorf("应标记 ICMPBlocked: %+v", res.Route)
	}
	check := findCheck(t, res.Checks, "route")
	if check.Status != "warn" || check.Severity != "info" {
		t.Errorf("route 检查异常: %+v", check)
	}
}

func TestBufferbloatWithHTTPServer(t *testing.T) {
	var loading atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lat":
			if loading.Load() {
				time.Sleep(80 * time.Millisecond)
			}
			w.WriteHeader(http.StatusNoContent)
		case "/down":
			loading.Store(true)
			defer loading.Store(false)
			buf := make([]byte, 16*1024)
			for {
				if _, err := w.Write(buf); err != nil {
					return
				}
				select {
				case <-r.Context().Done():
					return
				default:
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opts := Options{
		Nodes: []speed.Node{{Name: "local", LatencyURL: srv.URL + "/lat", DownloadURL: srv.URL + "/down?bytes={bytes}"}},
		Bufferbloat: BufferbloatOptions{
			IdleProbes:      2,
			LoadProbes:      2,
			LoadDuration:    400 * time.Millisecond,
			Connections:     1,
			ModerateDeltaMs: 10,
			SevereDeltaMs:   40,
			ChunkBytes:      64 * 1024,
			ProbeTimeout:    300 * time.Millisecond,
			UseEnvProxy:     false,
		},
		HTTPClient: srv.Client(),
	}
	bb, check := MeasureBufferbloat(context.Background(), opts)
	if bb.Grade != "severe" {
		t.Errorf("grade = %q, want severe (idle=%.2f loaded=%.2f delta=%.2f err=%s)", bb.Grade, bb.IdleAvgMs, bb.LoadedAvgMs, bb.DeltaMs, bb.Error)
	}
	if check.Status != "fail" || check.Severity != "critical" {
		t.Errorf("check = %+v", check)
	}
	if bb.BytesDownloaded <= 0 {
		t.Errorf("应测得下载字节: %d", bb.BytesDownloaded)
	}
	if bb.DeltaMs <= 40 {
		t.Errorf("delta = %.2f, want > 40", bb.DeltaMs)
	}
}

func TestBufferbloatNoNode(t *testing.T) {
	bb, check := MeasureBufferbloat(context.Background(), Options{})
	if bb.Grade != "unknown" || check.Status != "skip" || check.Error == "" {
		t.Errorf("无节点时应跳过并说明: bb=%+v check=%+v", bb, check)
	}
}

func TestPublicInfoEnabled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ip":"203.0.113.5","org":"AS123 Example ISP","country":"CN","city":"Beijing"}`))
	}))
	defer srv.Close()
	provider := &fakeProvider{netInfo: sysinfo.NetworkInfo{}, lookups: map[string]lookupReply{}}
	opts := Options{
		Provider:   provider,
		PublicInfo: PublicInfoOptions{Enabled: true, URL: srv.URL},
		HTTPClient: srv.Client(),
		DNS:        DNSOptions{Timeout: 50 * time.Millisecond, SlowThreshold: 10 * time.Millisecond},
	}
	res := Run(context.Background(), opts)
	if res.PublicInfo == nil || res.PublicInfo.IP != "203.0.113.5" || res.PublicInfo.Org == "" {
		t.Errorf("公网信息异常: %+v", res.PublicInfo)
	}
	check := findCheck(t, res.Checks, "public_info")
	if check.Status != "ok" {
		t.Errorf("public_info 检查异常: %+v", check)
	}
	if !strings.Contains(strings.Join(check.Evidence, " "), "203.0.113.5") {
		t.Errorf("evidence 应包含出口 IP: %v", check.Evidence)
	}
}
