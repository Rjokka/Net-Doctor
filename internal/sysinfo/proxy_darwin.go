//go:build darwin

package sysinfo

import (
	"context"
	"strings"
	"time"
)

func platformSystemProxy(ctx context.Context) ProxyInfo {
	info := ProxyInfo{Source: "scutil --proxy"}
	out, err := runCommand(ctx, 2*time.Second, "scutil", "--proxy")
	if err != nil {
		info.Notes = append(info.Notes, "scutil --proxy 不可用，仅采集环境变量")
		return info
	}
	kv := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) == 2 {
			kv[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
		}
	}
	join := func(enableKey, hostKey, portKey string) string {
		if kv[enableKey] != "1" {
			return ""
		}
		host := kv[hostKey]
		if host == "" {
			return ""
		}
		if port := kv[portKey]; port != "" && port != "0" {
			return host + ":" + port
		}
		return host
	}
	httpProxy := join("HTTPEnable", "HTTPProxy", "HTTPPort")
	httpsProxy := join("HTTPSEnable", "HTTPSProxy", "HTTPSPort")
	socksProxy := join("SOCKSEnable", "SOCKSProxy", "SOCKSPort")
	if httpProxy == "" {
		httpProxy = socksProxy
	}
	if httpsProxy == "" {
		httpsProxy = httpProxy
	}
	info.HTTPProxy = httpProxy
	info.HTTPSProxy = httpsProxy
	if kv["ProxyAutoConfigEnable"] == "1" {
		info.AutoConfigURL = kv["ProxyAutoConfigURLString"]
	}
	info.SystemEnabled = httpProxy != "" || httpsProxy != "" || info.AutoConfigURL != ""
	return info
}
