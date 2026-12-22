//go:build linux

package sysinfo

import (
	"bufio"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var tcpStates = map[string]string{
	"01": "ESTABLISHED",
	"02": "SYN_SENT",
	"03": "SYN_RECV",
	"04": "FIN_WAIT1",
	"05": "FIN_WAIT2",
	"06": "TIME_WAIT",
	"07": "CLOSE",
	"08": "CLOSE_WAIT",
	"09": "LAST_ACK",
	"0A": "LISTEN",
	"0B": "CLOSING",
	"0C": "NEW_SYN_RECV",
}

func platformTCPConnections(ctx context.Context, topN int) ConnectionsInfo {
	info := ConnectionsInfo{States: map[string]int{}}
	states, inodes, err := parseProcNetTCPFiles([]string{"/proc/net/tcp", "/proc/net/tcp6"})
	if err != nil {
		info.Degraded = true
		info.Note = "无法读取 /proc/net/tcp: " + err.Error()
		return info
	}
	info.States = states
	for _, n := range states {
		info.Total += n
	}
	if topN <= 0 {
		topN = 5
	}
	top, degraded := linuxTopProcesses(inodes, topN)
	info.Top = top
	if degraded {
		info.Degraded = true
		info.Note = "部分进程无权限读取 socket 归属，Top 进程仅统计当前用户可见部分"
	}
	return info
}

// parseProcNetTCPFiles 解析 /proc/net/tcp 与 tcp6，返回状态计数与 socket inode 列表。
func parseProcNetTCPFiles(paths []string) (map[string]int, []string, error) {
	states := map[string]int{}
	var inodes []string
	readAny := false
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		readAny = true
		scanner := bufio.NewScanner(f)
		first := true
		for scanner.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(scanner.Text())
			if len(fields) < 10 {
				continue
			}
			stateName := tcpStates[strings.ToUpper(fields[3])]
			if stateName == "" {
				stateName = "UNKNOWN"
			}
			states[stateName]++
			if inode := fields[9]; inode != "0" {
				inodes = append(inodes, inode)
			}
		}
		_ = f.Close()
	}
	if !readAny {
		return nil, nil, errors.New("未找到 /proc/net/tcp 或 /proc/net/tcp6")
	}
	return states, inodes, nil
}

func linuxTopProcesses(inodes []string, topN int) ([]ProcessConnections, bool) {
	wanted := map[string]bool{}
	for _, inode := range inodes {
		wanted["socket:["+inode+"]"] = true
	}
	counts := map[int]int{}
	degraded := false
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, true
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		fdDir := filepath.Join("/proc", entry.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				degraded = true
			}
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if wanted[target] {
				counts[pid]++
			}
		}
	}
	top := make([]ProcessConnections, 0, len(counts))
	for pid, count := range counts {
		name := "?"
		if b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm")); err == nil {
			name = strings.TrimSpace(string(b))
		}
		top = append(top, ProcessConnections{Name: name, PID: pid, Count: count})
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].Count != top[j].Count {
			return top[i].Count > top[j].Count
		}
		return top[i].PID < top[j].PID
	})
	if len(top) > topN {
		top = top[:topN]
	}
	return top, degraded
}
