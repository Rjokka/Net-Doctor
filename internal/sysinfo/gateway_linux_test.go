//go:build linux

package sysinfo

import (
	"context"
	"net"
	"strings"
	"testing"
)

const sampleProcNetRoute = `Iface	Destination	Gateway 	Flags	RefCnt	Use	Metric	Mask		MTU	Window	IRTT
eth0	00000000	0100100A	0003	0	0	100	00000000	0	0	0
eth1	00000000	0101A8C0	0003	0	0	50	00000000	0	0	0
eth0	0000100A	00000000	0001	0	0	0	0000F0FF	0	0	0
`

func TestParseProcNetRoute(t *testing.T) {
	gw, err := parseProcNetRoute(strings.NewReader(sampleProcNetRoute))
	if err != nil {
		t.Fatalf("parseProcNetRoute() error = %v", err)
	}
	// 选择 metric 更小的 192.168.1.1（0101A8C0 小端）。
	if gw != "192.168.1.1" {
		t.Errorf("gateway = %q, want 192.168.1.1", gw)
	}
}

func TestParseProcNetRouteNoDefault(t *testing.T) {
	content := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\neth0\t0000100A\t00000000\t0001\t0\t0\t0\t0000F0FF\n"
	if _, err := parseProcNetRoute(strings.NewReader(content)); err == nil {
		t.Fatal("没有默认路由时应返回错误")
	}
}

func TestParseProcNetRouteSkipsOnlinkDefault(t *testing.T) {
	content := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\n" +
		"eth0\t00000000\t00000000\t0001\t0\t0\t0\t00000000\n"
	if _, err := parseProcNetRoute(strings.NewReader(content)); err == nil {
		t.Fatal("网关为 0.0.0.0 或非网关标志时应跳过")
	}
}

func TestParseRouteIPv4(t *testing.T) {
	tests := map[string]string{
		"0100100A": "10.16.0.1",
		"0101A8C0": "192.168.1.1",
		"0100007F": "127.0.0.1",
	}
	for in, want := range tests {
		ip, err := parseRouteIPv4(in)
		if err != nil {
			t.Fatalf("parseRouteIPv4(%q) error = %v", in, err)
		}
		if ip.String() != want {
			t.Errorf("parseRouteIPv4(%q) = %s, want %s", in, ip.String(), want)
		}
	}
	if _, err := parseRouteIPv4("zzzz"); err == nil {
		t.Error("非法十六进制应返回错误")
	}
}

func TestDefaultGatewayReturnsValidIPOrEmpty(t *testing.T) {
	gw := DefaultGateway(context.Background())
	if gw == "" {
		t.Skip("当前环境无法读取默认网关")
	}
	ip := net.ParseIP(gw)
	if ip == nil || ip.To4() == nil {
		t.Fatalf("DefaultGateway() = %q，不是合法 IPv4", gw)
	}
}
