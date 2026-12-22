//go:build windows

package sysinfo

import (
	"context"
	"strings"
	"time"
)

func platformProxyProcesses(ctx context.Context) []string {
	out, err := runCommand(ctx, 3*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", `Get-Process | Select-Object -ExpandProperty ProcessName`)
	if err != nil {
		return nil
	}
	return filterProxyProcessNames(strings.Split(string(out), "\n"))
}
