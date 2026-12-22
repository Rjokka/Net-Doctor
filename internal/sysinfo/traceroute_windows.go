//go:build windows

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
		Method: "tracert",
		Note:   "简化 tracert（每跳最多 3 次探测，-d 不解析主机名）；ICMP 被屏蔽时会显示超时",
	}
	out, err := runCommand(ctx, timeout, "tracert", "-d", "-h", strconv.Itoa(maxHops), "-w", "1000", target)
	text := string(out)
	if strings.TrimSpace(text) != "" {
		res.Hops = parseWindowsTracert(text)
	}
	if err != nil && len(res.Hops) == 0 {
		res.Error = "tracert 执行失败: " + err.Error()
	}
	return res
}
