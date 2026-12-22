//go:build linux

package sysinfo

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
)

// platformDefaultGateway 在 Linux 上解析 /proc/net/route 获取默认网关。
func platformDefaultGateway(ctx context.Context) string {
	if err := ctx.Err(); err != nil {
		return ""
	}
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return ""
	}
	defer f.Close()
	gw, err := parseProcNetRoute(f)
	if err != nil {
		return ""
	}
	return gw
}

// parseProcNetRoute 从 /proc/net/route 内容中选出 metric 最小的 IPv4 默认网关。
func parseProcNetRoute(r io.Reader) (string, error) {
	scanner := bufio.NewScanner(r)
	bestMetric := -1
	bestGW := ""
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if lineNo == 1 || line == "" {
			continue // 跳过表头与空行
		}
		fields := strings.Fields(line)
		if len(fields) < 8 {
			continue
		}
		if fields[1] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fields[3], 16, 32)
		if err != nil || flags&0x2 == 0 { // RTF_GATEWAY
			continue
		}
		ip, err := parseRouteIPv4(fields[2])
		if err != nil || ip.Equal(net.IPv4zero) {
			continue
		}
		metric, err := strconv.Atoi(fields[6])
		if err != nil {
			continue
		}
		if bestMetric == -1 || metric < bestMetric {
			bestMetric = metric
			bestGW = ip.String()
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	if bestGW == "" {
		return "", fmt.Errorf("未找到默认网关")
	}
	return bestGW, nil
}

// parseRouteIPv4 解析 /proc/net/route 中的小端十六进制 IPv4 地址。
func parseRouteIPv4(hexAddr string) (net.IP, error) {
	v, err := strconv.ParseUint(hexAddr, 16, 32)
	if err != nil {
		return nil, fmt.Errorf("无效的路由地址 %q: %w", hexAddr, err)
	}
	return net.IPv4(byte(v), byte(v>>8), byte(v>>16), byte(v>>24)).To4(), nil
}
