//go:build darwin

package sysinfo

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"
)

func platformTCPConnections(ctx context.Context, topN int) ConnectionsInfo {
	info := ConnectionsInfo{States: map[string]int{}}
	out, err := runCommand(ctx, 3*time.Second, "netstat", "-an", "-p", "tcp")
	if err != nil {
		info.Degraded = true
		info.Note = "netstat 不可用: " + err.Error()
		return info
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		if !strings.HasPrefix(fields[0], "tcp") {
			continue
		}
		state := fields[5]
		if state == "" {
			state = "UNKNOWN"
		}
		info.States[state]++
		info.Total++
	}
	if topN <= 0 {
		topN = 5
	}
	lsofOut, err := runCommand(ctx, 4*time.Second, "lsof", "-nP", "-iTCP")
	if err != nil {
		info.Degraded = true
		info.Note = "lsof 不可用或权限不足，Top 进程不可用"
		return info
	}
	type agg struct {
		name  string
		pid   int
		count int
	}
	byPID := map[int]*agg{}
	for _, line := range strings.Split(string(lsofOut), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		pid, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		item := byPID[pid]
		if item == nil {
			item = &agg{name: fields[0], pid: pid}
			byPID[pid] = item
		}
		item.count++
	}
	list := make([]*agg, 0, len(byPID))
	for _, v := range byPID {
		list = append(list, v)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].count > list[j].count })
	for i, item := range list {
		if i >= topN {
			break
		}
		info.Top = append(info.Top, ProcessConnections{Name: item.name, PID: item.pid, Count: item.count})
	}
	return info
}
