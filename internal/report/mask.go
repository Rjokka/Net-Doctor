package report

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

var (
	macRe  = regexp.MustCompile(`(?i)\b([0-9a-f]{2}(?::[0-9a-f]{2}){5})\b`)
	ipv4Re = regexp.MustCompile(`\b(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})\b`)
	ipv6Re = regexp.MustCompile(`\b([0-9a-fA-F]{1,4}:[0-9a-fA-F]{0,4}:[0-9a-fA-F:]{2,})\b`)
)

// Clone 深拷贝报告，避免修改原始数据。
func Clone(r *Report) *Report {
	if r == nil {
		return nil
	}
	data, err := json.Marshal(r)
	if err != nil {
		return r
	}
	var out Report
	if err := json.Unmarshal(data, &out); err != nil {
		return r
	}
	return &out
}

// Mask 返回脱敏后的报告副本：MAC 与公网 IP 默认脱敏，代理凭据始终脱敏。
func Mask(r *Report) *Report {
	out := Clone(r)
	if out == nil {
		return nil
	}
	var publicIP string
	if out.Diagnosis != nil && out.Diagnosis.PublicInfo != nil && out.Diagnosis.PublicInfo.Enabled {
		publicIP = out.Diagnosis.PublicInfo.IP
		if publicIP != "" {
			masked := MaskIP(publicIP)
			out.Diagnosis.PublicInfo.IP = masked
			for i := range out.Diagnosis.Checks {
				if out.Diagnosis.Checks[i].ID == "public_info" {
					out.Diagnosis.Checks[i].Evidence = replaceStringInSlice(out.Diagnosis.Checks[i].Evidence, publicIP, masked)
					out.Diagnosis.Checks[i].Metrics = replaceStringInMap(out.Diagnosis.Checks[i].Metrics, publicIP, masked)
				}
			}
		}
	}
	if out.Diagnosis != nil {
		if out.Diagnosis.Local != nil {
			for i := range out.Diagnosis.Local.Interfaces {
				out.Diagnosis.Local.Interfaces[i].HardwareAddr = MaskMAC(out.Diagnosis.Local.Interfaces[i].HardwareAddr)
			}
		}
		if out.Diagnosis.Proxy != nil {
			for i := range out.Diagnosis.Proxy.Env {
				out.Diagnosis.Proxy.Env[i].Value = MaskURL(out.Diagnosis.Proxy.Env[i].Value)
			}
			out.Diagnosis.Proxy.HTTPProxy = MaskURL(out.Diagnosis.Proxy.HTTPProxy)
			out.Diagnosis.Proxy.HTTPSProxy = MaskURL(out.Diagnosis.Proxy.HTTPSProxy)
		}
	}
	for i := range out.Findings {
		for j := range out.Findings[i].Evidence {
			out.Findings[i].Evidence[j].Value = maskSensitiveText(out.Findings[i].Evidence[j].Value, publicIP)
		}
	}
	out.Masked = true
	return out
}

// Unmasked 返回未脱敏副本（用于用户显式开启显示敏感信息）。
func Unmasked(r *Report) *Report {
	out := Clone(r)
	if out == nil {
		return nil
	}
	out.Masked = false
	return out
}

// MaskMAC 保留 OUI 前三段，其余以 ** 代替。
func MaskMAC(mac string) string {
	mac = strings.TrimSpace(mac)
	if mac == "" {
		return ""
	}
	parts := strings.Split(strings.ReplaceAll(mac, "-", ":"), ":")
	if len(parts) != 6 {
		return "**"
	}
	return strings.ToLower(parts[0]) + ":" + strings.ToLower(parts[1]) + ":" + strings.ToLower(parts[2]) + ":**:**:**"
}

// MaskIP 脱敏公网 IP：IPv4 保留前两段，IPv6 保留前两组。
func MaskIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return ""
	}
	if strings.Contains(ip, ":") {
		parts := strings.Split(ip, ":")
		if len(parts) >= 2 {
			return parts[0] + ":" + parts[1] + ":*:*:*:*:*:*"
		}
		return "*:*"
	}
	parts := strings.Split(ip, ".")
	if len(parts) == 4 {
		return parts[0] + "." + parts[1] + ".*.*"
	}
	return "***.***.***.***"
}

// MaskURL 脱敏 URL 中的用户名/密码。
func MaskURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	u.User = url.UserPassword("***", "***")
	return u.String()
}

func maskSensitiveText(s, publicIP string) string {
	if publicIP != "" {
		s = strings.ReplaceAll(s, publicIP, MaskIP(publicIP))
	}
	s = macRe.ReplaceAllStringFunc(s, func(m string) string { return MaskMAC(m) })
	return s
}

func replaceStringInSlice(items []string, old, new string) []string {
	if old == "" {
		return items
	}
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = strings.ReplaceAll(item, old, new)
	}
	return out
}

func replaceStringInMap(m map[string]any, old, new string) map[string]any {
	if m == nil || old == "" {
		return m
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = strings.ReplaceAll(s, old, new)
		} else {
			out[k] = v
		}
	}
	return out
}
