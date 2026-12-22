//go:build darwin

package sysinfo

import (
	"bufio"
	"bytes"
	"context"
	"strings"
)

// platformDefaultGateway 在 macOS 上调用 `route -n get default` 获取默认网关。
func platformDefaultGateway(ctx context.Context) string {
	out, err := runCommand(ctx, defaultCommandTimeout, "route", "-n", "get", "default")
	if err != nil {
		return ""
	}
	return parseRouteGetDefault(out)
}

// parseRouteGetDefault 从 `route -n get default` 输出中解析 gateway 字段。
func parseRouteGetDefault(out []byte) string {
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "gateway:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "gateway:"))
		}
	}
	return ""
}
