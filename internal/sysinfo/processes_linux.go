//go:build linux

package sysinfo

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func platformProxyProcesses(ctx context.Context) []string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if ctx.Err() != nil {
			break
		}
		if !entry.IsDir() {
			continue
		}
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
		if err != nil {
			continue
		}
		names = append(names, strings.TrimSpace(string(b)))
	}
	return filterProxyProcessNames(names)
}
