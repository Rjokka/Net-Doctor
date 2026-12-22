//go:build windows

package sysinfo

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"strconv"
	"strings"
)

// platformDefaultGateway 在 Windows 上调用 `route print -4 0.0.0.0` 获取默认网关。
// 直接传参不经过 shell，避免转义问题；输出中的数字与点号不受本地代码页影响。
func platformDefaultGateway(ctx context.Context) string {
	out, err := runCommand(ctx, defaultCommandTimeout, "route", "print", "-4", "0.0.0.0")
	if err != nil {
		return ""
	}
	return parseWindowsRoutePrint(out)
}

// parseWindowsRoutePrint 从 `route print -4 0.0.0.0` 输出中选出 metric 最小的默认网关。
// 典型行：0.0.0.0  0.0.0.0  192.168.1.1  192.168.1.10  25
func parseWindowsRoutePrint(out []byte) string {
	scanner := bufio.NewScanner(bytes.NewReader(out))
	bestMetric := -1
	bestGW := ""
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 {
			continue
		}
		if fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" {
			continue
		}
		gw := net.ParseIP(fields[2])
		iface := net.ParseIP(fields[3])
		if gw == nil || gw.To4() == nil || iface == nil {
			continue
		}
		metric, err := strconv.Atoi(fields[4])
		if err != nil {
			continue
		}
		if bestMetric == -1 || metric < bestMetric {
			bestMetric = metric
			bestGW = gw.To4().String()
		}
	}
	return bestGW
}
