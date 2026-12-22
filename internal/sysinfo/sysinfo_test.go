package sysinfo

import (
	"context"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSanitizeProxyValue(t *testing.T) {
	got := sanitizeProxyValue("HTTPS_PROXY", "http://user:secret@127.0.0.1:8080")
	if strings.Contains(got, "secret") || strings.Contains(got, "user") {
		t.Errorf("凭据未脱敏: %q", got)
	}
	if !strings.Contains(got, "127.0.0.1:8080") {
		t.Errorf("地址应保留: %q", got)
	}
	plain := "http://127.0.0.1:8080"
	if sanitizeProxyValue("HTTP_PROXY", plain) != plain {
		t.Errorf("无凭据代理地址不应改变")
	}
	noProxy := "localhost,127.0.0.1"
	if sanitizeProxyValue("NO_PROXY", noProxy) != noProxy {
		t.Errorf("NO_PROXY 应原样保留")
	}
}

func TestFilterProxyProcessNames(t *testing.T) {
	got := filterProxyProcessNames([]string{"clash", "bash", "v2ray-core", "mihomo", "unknown", "CLASH", "tailscaled", "net-doctor"})
	want := []string{"clash", "v2ray-core", "mihomo", "tailscaled"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("filterProxyProcessNames = %v, want %v", got, want)
	}
}

func TestParseSpeedMbps(t *testing.T) {
	tests := map[string]int{
		"1 Gbps":      1000,
		"100 Mbps":    100,
		"2.5 Gbps":    2500,
		"10 Mbps":     10,
		"1000000000":  1000000000,
		"":            0,
		"not-a-speed": 0,
	}
	for in, want := range tests {
		if got := parseSpeedMbps(in); got != want {
			t.Errorf("parseSpeedMbps(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseUnixTraceroute(t *testing.T) {
	out := `traceroute to 1.1.1.1 (1.1.1.1), 15 hops max, 60 byte packets
 1  _gateway (192.168.1.1)  1.234 ms
 2  * * *
 3  10.0.0.1  15.5 ms
 4  203.0.113.1  160.25 ms
`
	hops := parseUnixTraceroute(out)
	if len(hops) != 4 {
		t.Fatalf("len(hops) = %d, want 4: %+v", len(hops), hops)
	}
	if hops[0].Hop != 1 || hops[0].Address != "192.168.1.1" || len(hops[0].RTTMs) != 1 || hops[0].RTTMs[0] != 1.234 {
		t.Errorf("hop0 = %+v", hops[0])
	}
	if !hops[1].Timeout || hops[1].Address != "" {
		t.Errorf("hop1 应为超时: %+v", hops[1])
	}
	if hops[3].Address != "203.0.113.1" || hops[3].RTTMs[0] != 160.25 {
		t.Errorf("hop3 = %+v", hops[3])
	}
}

func TestParseWindowsTracert(t *testing.T) {
	out := `通过最多 15 个跃点跟踪到 1.1.1.1 的路由

  1     1 ms     1 ms     1 ms  192.168.1.1
  2     *        *        *     请求超时。
  3    12 ms    11 ms    13 ms  10.0.0.1
`
	hops := parseWindowsTracert(out)
	if len(hops) != 3 {
		t.Fatalf("len(hops) = %d, want 3: %+v", len(hops), hops)
	}
	if hops[0].Address != "192.168.1.1" || len(hops[0].RTTMs) != 3 || hops[0].RTTMs[0] != 1 {
		t.Errorf("hop0 = %+v", hops[0])
	}
	if !hops[1].Timeout {
		t.Errorf("hop1 应为超时: %+v", hops[1])
	}
	if hops[2].Address != "10.0.0.1" {
		t.Errorf("hop2 = %+v", hops[2])
	}
}

func TestListeningLocalPorts(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	open := ListeningLocalPorts(context.Background(), []int{port}, 200*time.Millisecond)
	if len(open) != 1 || open[0] != port {
		t.Errorf("open = %v, want [%d]", open, port)
	}
}
