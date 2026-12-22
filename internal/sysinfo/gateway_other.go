//go:build !linux && !darwin && !windows

package sysinfo

import "context"

// platformDefaultGateway 在未适配的平台上返回空字符串（降级处理）。
func platformDefaultGateway(ctx context.Context) string {
	return ""
}
