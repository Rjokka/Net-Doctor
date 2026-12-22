package sysinfo

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	ipv4Re    = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	rttMsRe   = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*ms`)
	hopLineRe = regexp.MustCompile(`^\s*(\d+)\s+(.*)$`)
)

// parseUnixTraceroute 解析 Linux/macOS `traceroute -n` 输出。
func parseUnixTraceroute(out string) []TracerouteHop {
	var hops []TracerouteHop
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		m := hopLineRe.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		hopNum, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		rest := m[2]
		hop := TracerouteHop{Hop: hopNum}
		if ip := ipv4Re.FindString(rest); ip != "" {
			hop.Address = ip
		}
		for _, rm := range rttMsRe.FindAllStringSubmatch(rest, -1) {
			if v, err := strconv.ParseFloat(rm[1], 64); err == nil {
				hop.RTTMs = append(hop.RTTMs, v)
			}
		}
		if hop.Address == "" && len(hop.RTTMs) == 0 && strings.Contains(rest, "*") {
			hop.Timeout = true
		}
		hops = append(hops, hop)
	}
	return hops
}

// parseWindowsTracert 解析 Windows `tracert -d` 输出。
func parseWindowsTracert(out string) []TracerouteHop {
	var hops []TracerouteHop
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		m := hopLineRe.FindStringSubmatch(line)
		if len(m) != 3 {
			continue
		}
		hopNum, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		rest := m[2]
		hop := TracerouteHop{Hop: hopNum}
		if ip := ipv4Re.FindString(rest); ip != "" {
			hop.Address = ip
		}
		for _, rm := range rttMsRe.FindAllStringSubmatch(rest, -1) {
			if v, err := strconv.ParseFloat(rm[1], 64); err == nil {
				hop.RTTMs = append(hop.RTTMs, v)
			}
		}
		if hop.Address == "" && len(hop.RTTMs) == 0 {
			hop.Timeout = true
		}
		hops = append(hops, hop)
	}
	return hops
}
