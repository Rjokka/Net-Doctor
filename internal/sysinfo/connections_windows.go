//go:build windows

package sysinfo

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

func platformTCPConnections(ctx context.Context, topN int) ConnectionsInfo {
	info := ConnectionsInfo{States: map[string]int{}}
	if topN <= 0 {
		topN = 5
	}
	script := `$c = Get-NetTCPConnection -ErrorAction SilentlyContinue; ` +
		`$states = @($c | Group-Object State | ForEach-Object { @{ name=$_.Name; count=$_.Count } }); ` +
		`$top = @($c | Group-Object OwningProcess | Sort-Object Count -Descending | Select-Object -First ` + itoa(topN) + ` | ForEach-Object { $p = Get-Process -Id $_.Name -ErrorAction SilentlyContinue; @{ name= if ($p) { $p.ProcessName } else { $_.Name }; pid=[int]$_.Name; count=$_.Count } }); ` +
		`@{ total=$c.Count; states=$states; top=$top } | ConvertTo-Json -Depth 4 -Compress`
	out, err := runCommand(ctx, 5*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		info.Degraded = true
		info.Note = "Get-NetTCPConnection 不可用或权限不足: " + err.Error()
		return info
	}
	var parsed struct {
		Total  int `json:"total"`
		States []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"states"`
		Top []struct {
			Name  string `json:"name"`
			PID   int    `json:"pid"`
			Count int    `json:"count"`
		} `json:"top"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &parsed); err != nil {
		info.Degraded = true
		info.Note = "解析连接统计失败: " + err.Error()
		return info
	}
	info.Total = parsed.Total
	for _, s := range parsed.States {
		info.States[s.Name] = s.Count
	}
	for _, t := range parsed.Top {
		info.Top = append(info.Top, ProcessConnections{Name: t.Name, PID: t.PID, Count: t.Count})
	}
	return info
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
