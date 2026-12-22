//go:build linux

package sysinfo

import (
	"bufio"
	"context"
	"os"
	"strings"
)

func platformSystemDNS(ctx context.Context) DNSInfo {
	info := DNSInfo{Source: "/etc/resolv.conf"}
	seen := map[string]bool{}
	addFrom := func(path string) {
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) >= 2 && strings.EqualFold(fields[0], "nameserver") {
				server := strings.TrimSpace(fields[1])
				if server != "" && !seen[server] {
					seen[server] = true
					info.Servers = append(info.Servers, server)
				}
			}
		}
	}
	addFrom("/etc/resolv.conf")
	// systemd-resolved 存根地址：补充真实上游 DNS
	if len(info.Servers) > 0 && (info.Servers[0] == "127.0.0.53" || info.Servers[0] == "127.0.0.54") {
		addFrom("/run/systemd/resolve/resolv.conf")
		info.Source = "/etc/resolv.conf + systemd-resolved"
	}
	return info
}
