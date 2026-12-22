package sysinfo

import "strings"

func isTUNName(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{"tun", "tap", "wg", "utun", "ipsec", "ppp", "tailscale", "zt"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func isWirelessName(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasPrefix(lower, "wl") || strings.HasPrefix(lower, "wlan") || strings.HasPrefix(lower, "wifi")
}

func isVirtualName(name string) bool {
	lower := strings.ToLower(name)
	for _, prefix := range []string{"docker", "veth", "br-", "virbr", "vmnet", "cni", "flannel", "cali", "vxlan", "dummy"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func bandFromFreq(freq int) string {
	switch {
	case freq >= 5925:
		return "6GHz"
	case freq >= 4900:
		return "5GHz"
	case freq > 0:
		return "2.4GHz"
	default:
		return ""
	}
}

func standardFromFreq(freq int) string {
	switch {
	case freq >= 5925:
		return "Wi-Fi 6E/7"
	case freq >= 4900:
		return "Wi-Fi 5/6"
	case freq > 0:
		return "Wi-Fi 4/5"
	default:
		return ""
	}
}

func standardFromPHY(rest, band string) string {
	upper := strings.ToUpper(rest)
	switch {
	case strings.Contains(upper, "EHT"):
		return "Wi-Fi 7"
	case strings.Contains(upper, "HE"):
		return "Wi-Fi 6"
	case strings.Contains(upper, "VHT"):
		return "Wi-Fi 5"
	case strings.Contains(upper, "HT"):
		return "Wi-Fi 4"
	case band == "6GHz":
		return "Wi-Fi 6E/7"
	case band == "5GHz":
		return "Wi-Fi 5/6"
	default:
		return ""
	}
}

func signalPctFromDBm(dbm int) int {
	pct := (dbm + 100) * 2
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return pct
}
