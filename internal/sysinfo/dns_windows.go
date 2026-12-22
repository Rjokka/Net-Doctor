//go:build windows

package sysinfo

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

func platformSystemDNS(ctx context.Context) DNSInfo {
	script := `Get-DnsClientServerAddress -AddressFamily IPv4 | Select-Object InterfaceAlias,ServerAddresses | ConvertTo-Json -Compress`
	out, err := runCommand(ctx, 3*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return DNSInfo{Source: "Get-DnsClientServerAddress 不可用"}
	}
	type row struct {
		InterfaceAlias  string   `json:"InterfaceAlias"`
		ServerAddresses []string `json:"ServerAddresses"`
	}
	var rows []row
	text := strings.TrimSpace(string(out))
	if text == "" {
		return DNSInfo{Source: "Get-DnsClientServerAddress"}
	}
	if strings.HasPrefix(text, "{") {
		var one row
		if err := json.Unmarshal([]byte(text), &one); err == nil {
			rows = []row{one}
		}
	} else {
		_ = json.Unmarshal([]byte(text), &rows)
	}
	info := DNSInfo{Source: "Get-DnsClientServerAddress"}
	seen := map[string]bool{}
	for _, r := range rows {
		for _, s := range r.ServerAddresses {
			s = strings.TrimSpace(s)
			if s != "" && !seen[s] {
				seen[s] = true
				info.Servers = append(info.Servers, s)
			}
		}
	}
	return info
}
