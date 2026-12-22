//go:build linux || darwin

package sysinfo

import (
	"context"
	"strconv"
	"strings"
	"time"
)

func platformTraceroute(ctx context.Context, target string, maxHops int, timeout time.Duration) TracerouteResult {
	res := TracerouteResult{
		Target: target,
		Method: "traceroute-udp",
		Note:   "简化 traceroute（每跳 1 次探测）；部分路由/防火墙屏蔽 ICMP 时会显示超时",
	}
	out, err := runCommand(ctx, timeout, "traceroute", "-n", "-w", "1", "-q", "1", "-m", strconv.Itoa(maxHops), target)
	text := string(out)
	if strings.TrimSpace(text) != "" {
		res.Hops = parseUnixTraceroute(text)
	}
	if err != nil && len(res.Hops) == 0 {
		res.Error = "traceroute 不可用或执行失败（可能未安装/权限不足）: " + err.Error()
		res.Note = "无法执行 traceroute；可尝试安装 traceroute 或使用路由器管理页面查看路由"
	}
	return res
}
