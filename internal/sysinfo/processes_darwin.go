//go:build darwin

package sysinfo

import (
	"context"
	"path/filepath"
	"strings"
	"time"
)

func platformProxyProcesses(ctx context.Context) []string {
	out, err := runCommand(ctx, 2*time.Second, "ps", "-axo", "comm=")
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		names = append(names, filepath.Base(line))
	}
	return filterProxyProcessNames(names)
}
