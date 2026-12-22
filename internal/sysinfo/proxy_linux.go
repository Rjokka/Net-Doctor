//go:build linux

package sysinfo

import (
	"context"
	"strings"
	"time"
)

func platformSystemProxy(ctx context.Context) ProxyInfo {
	info := ProxyInfo{Source: "env/gsettings"}
	out, err := runCommand(ctx, 2*time.Second, "gsettings", "get", "org.gnome.system.proxy", "mode")
	if err != nil {
		info.Notes = append(info.Notes, "未检测到 GNOME gsettings 或不可用，仅采集环境变量")
		return info
	}
	mode := strings.Trim(strings.TrimSpace(string(out)), "'\"")
	if mode != "manual" {
		return info
	}
	info.SystemEnabled = true
	info.HTTPProxy = gnomeProxy(ctx, "http")
	info.HTTPSProxy = gnomeProxy(ctx, "https")
	info.NoProxy = gnomeProxy(ctx, "ignore-hosts")
	return info
}

func gnomeProxy(ctx context.Context, schema string) string {
	hostOut, err := runCommand(ctx, 2*time.Second, "gsettings", "get", "org.gnome.system.proxy."+schema, "host")
	if err != nil {
		return ""
	}
	host := strings.Trim(strings.TrimSpace(string(hostOut)), "'\"")
	if host == "" {
		return ""
	}
	portOut, _ := runCommand(ctx, 2*time.Second, "gsettings", "get", "org.gnome.system.proxy."+schema, "port")
	port := strings.TrimSpace(string(portOut))
	if port != "" && port != "0" {
		return host + ":" + port
	}
	return host
}
