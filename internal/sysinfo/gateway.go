// Package sysinfo 封装平台相关的系统网络信息采集。
// 所有外部命令调用都必须带超时，并在失败时优雅降级。
package sysinfo

import (
	"context"
	"net"
	"os/exec"
	"time"
)

// defaultCommandTimeout 是采集系统信息时外部命令的默认超时。
const defaultCommandTimeout = 3 * time.Second

// DefaultGateway 返回 IPv4 默认网关地址；无法确定时返回空字符串。
// 实现按平台拆分在 gateway_linux.go / gateway_darwin.go / gateway_windows.go。
func DefaultGateway(ctx context.Context) string {
	if gw := platformDefaultGateway(ctx); gw != "" {
		if ip := net.ParseIP(gw); ip != nil && ip.To4() != nil {
			return ip.To4().String()
		}
	}
	return ""
}

// runCommand 执行外部命令并带超时，返回标准输出与标准错误。
func runCommand(ctx context.Context, timeout time.Duration, name string, args ...string) ([]byte, error) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// 直接传参而不经过 shell，避免 Windows 下的转义与编码问题。
	cmd := exec.CommandContext(runCtx, name, args...)
	return cmd.CombinedOutput()
}
