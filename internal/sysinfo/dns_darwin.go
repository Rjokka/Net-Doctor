//go:build darwin

package sysinfo

import (
	"bufio"
	"context"
	"os"
	"regexp"
	"strings"
	"time"
)

var scutilDNSRe = regexp.MustCompile(`nameserver\[\d+\]\s*:\s*(\S+)`)

func platformSystemDNS(ctx context.Context) DNSInfo {
	out, err := runCommand(ctx, 2*time.Second, "scutil", "--dns")
	if err == nil {
		servers := parseScutilDNS(string(out))
		if len(servers) > 0 {
			return DNSInfo{Servers: servers, Source: "scutil --dns"}
		}
	}
	info := DNSInfo{Source: "/etc/resolv.conf"}
	f, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return info
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	seen := map[string]bool{}
	for scanner.Scan() {
		fields := strings.Fields(strings.TrimSpace(scanner.Text()))
		if len(fields) >= 2 && fields[0] == "nameserver" && !seen[fields[1]] {
			seen[fields[1]] = true
			info.Servers = append(info.Servers, fields[1])
		}
	}
	return info
}

func parseScutilDNS(out string) []string {
	var servers []string
	seen := map[string]bool{}
	for _, m := range scutilDNSRe.FindAllStringSubmatch(out, -1) {
		if len(m) == 2 && !seen[m[1]] {
			seen[m[1]] = true
			servers = append(servers, m[1])
		}
	}
	return servers
}
