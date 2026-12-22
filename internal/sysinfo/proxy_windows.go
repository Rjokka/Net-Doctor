//go:build windows

package sysinfo

import (
	"context"
	"regexp"
	"strings"
	"time"
)

var regValueRe = regexp.MustCompile(`(?m)^\s*(\S+)\s+REG_\w+\s+(.*?)\s*$`)

func platformSystemProxy(ctx context.Context) ProxyInfo {
	info := ProxyInfo{Source: "registry HKCU Internet Settings"}
	out, err := runCommand(ctx, 3*time.Second, "reg", "query", `HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings`)
	if err != nil {
		info.Notes = append(info.Notes, "无法读取注册表 Internet Settings，仅采集环境变量")
		return info
	}
	values := map[string]string{}
	for _, m := range regValueRe.FindAllStringSubmatch(string(out), -1) {
		if len(m) == 3 {
			values[m[1]] = strings.TrimSpace(m[2])
		}
	}
	info.SystemEnabled = values["ProxyEnable"] == "0x1" || values["ProxyEnable"] == "1" || values["AutoConfigURL"] != ""
	info.AutoConfigURL = values["AutoConfigURL"]
	rawProxy := values["ProxyServer"]
	if rawProxy != "" {
		if strings.Contains(rawProxy, "=") {
			for _, part := range strings.Split(rawProxy, ";") {
				kv := strings.SplitN(part, "=", 2)
				if len(kv) != 2 {
					continue
				}
				switch strings.ToLower(strings.TrimSpace(kv[0])) {
				case "http":
					info.HTTPProxy = strings.TrimSpace(kv[1])
				case "https":
					info.HTTPSProxy = strings.TrimSpace(kv[1])
				}
			}
		} else {
			info.HTTPProxy = rawProxy
			info.HTTPSProxy = rawProxy
		}
	}
	if v := values["ProxyOverride"]; v != "" {
		info.NoProxy = v
	}
	return info
}
