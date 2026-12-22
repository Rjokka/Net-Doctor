//go:build windows

package sysinfo

import (
	"context"
	"encoding/json"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type winAdapter struct {
	Name                 string `json:"Name"`
	InterfaceDescription string `json:"InterfaceDescription"`
	Status               string `json:"Status"`
	LinkSpeed            string `json:"LinkSpeed"`
	MediaType            string `json:"MediaType"`
	MacAddress           string `json:"MacAddress"`
}

func platformInterfaces(ctx context.Context) []InterfaceInfo {
	script := `Get-NetAdapter | Select-Object Name,InterfaceDescription,Status,LinkSpeed,MediaType,MacAddress | ConvertTo-Json -Compress`
	out, err := runCommand(ctx, 4*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	if err != nil {
		return nil
	}
	var adapters []winAdapter
	text := strings.TrimSpace(string(out))
	if text == "" {
		return nil
	}
	if strings.HasPrefix(text, "{") {
		var one winAdapter
		if err := json.Unmarshal([]byte(text), &one); err == nil {
			adapters = []winAdapter{one}
		}
	} else {
		_ = json.Unmarshal([]byte(text), &adapters)
	}

	wifi := windowsWiFiInfo(ctx)
	goIfs, _ := net.Interfaces()
	goMap := map[string]net.Interface{}
	for _, gi := range goIfs {
		goMap[gi.Name] = gi
	}
	outIfs := make([]InterfaceInfo, 0, len(adapters))
	for _, a := range adapters {
		info := InterfaceInfo{
			Name:         a.Name,
			Description:  a.InterfaceDescription,
			HardwareAddr: a.MacAddress,
			Up:           strings.EqualFold(a.Status, "Up"),
			SpeedMbps:    parseSpeedMbps(a.LinkSpeed),
		}
		if gi, ok := goMap[a.Name]; ok {
			info.MTU = gi.MTU
			if info.HardwareAddr == "" {
				info.HardwareAddr = gi.HardwareAddr.String()
			}
			if addrs, err := gi.Addrs(); err == nil {
				for _, addr := range addrs {
					ip, _, err := net.ParseCIDR(addr.String())
					if err != nil {
						continue
					}
					if v4 := ip.To4(); v4 != nil {
						info.IPv4 = append(info.IPv4, v4.String())
					} else if ip.To16() != nil {
						info.IPv6 = append(info.IPv6, ip.String())
					}
				}
			}
		}
		lowerDesc := strings.ToLower(a.InterfaceDescription)
		lowerName := strings.ToLower(a.Name)
		isWifi := strings.Contains(lowerDesc, "wi-fi") || strings.Contains(lowerDesc, "wireless") ||
			strings.Contains(lowerDesc, "wlan") || strings.Contains(strings.ToLower(a.MediaType), "802.11")
		isTun := containsAny(lowerDesc, "tap-windows", "wintun", "wireguard", "openvpn", "tun ", "tailscale", "zerotier") ||
			strings.Contains(lowerName, "tun") || strings.Contains(lowerName, "wg")
		isVirtual := containsAny(lowerDesc, "virtual", "vmware", "hyper-v", "virtualbox", "vbox", "docker", "wsl", "loopback", "pseudo")
		switch {
		case strings.Contains(lowerDesc, "loopback") || lowerName == "loopback":
			info.Type = "loopback"
		case isTun:
			info.Type = "tun"
			info.IsTUN = true
			info.IsVirtual = true
		case isWifi:
			info.Type = "wifi"
			if wifi != nil {
				copy := *wifi
				info.Wireless = &copy
				if copy.LinkSpeedMbps > 0 {
					info.SpeedMbps = copy.LinkSpeedMbps
				}
			}
		case isVirtual:
			info.Type = "virtual"
			info.IsVirtual = true
		case info.Up:
			info.Type = "ethernet"
		default:
			info.Type = "other"
		}
		outIfs = append(outIfs, info)
	}
	return outIfs
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

var (
	netshSSIDRe   = regexp.MustCompile(`(?im)^\s*SSID\s*:\s*(.+?)\s*$`)
	netshSignalRe = regexp.MustCompile(`(?im)^\s*Signal\s*:\s*(\d+)\s*%`)
	netshRadioRe  = regexp.MustCompile(`(?im)^\s*Radio type\s*:\s*(.+?)\s*$`)
	netshRxRe     = regexp.MustCompile(`(?im)^\s*Receive rate \(Mbps\)\s*:\s*([0-9.]+)`)
	netshTxRe     = regexp.MustCompile(`(?im)^\s*Transmit rate \(Mbps\)\s*:\s*([0-9.]+)`)
	netshChanRe   = regexp.MustCompile(`(?im)^\s*Channel\s*:\s*(\d+)`)
)

func windowsWiFiInfo(ctx context.Context) *WirelessInfo {
	out, err := runCommand(ctx, 3*time.Second, "netsh", "wlan", "show", "interfaces")
	if err != nil {
		return nil
	}
	text := string(out)
	w := &WirelessInfo{}
	if m := netshSSIDRe.FindStringSubmatch(text); len(m) == 2 {
		w.SSID = strings.TrimSpace(m[1])
	}
	if m := netshSignalRe.FindStringSubmatch(text); len(m) == 2 {
		if pct, err := strconv.Atoi(m[1]); err == nil {
			w.SignalPct = pct
			w.SignalDBm = pct/2 - 100
		}
	}
	if m := netshRadioRe.FindStringSubmatch(text); len(m) == 2 {
		radio := strings.ToLower(m[1])
		switch {
		case strings.Contains(radio, "ax"):
			w.Standard = "Wi-Fi 6/6E"
		case strings.Contains(radio, "ac"):
			w.Standard = "Wi-Fi 5"
		case strings.Contains(radio, "n"):
			w.Standard = "Wi-Fi 4"
		default:
			w.Standard = strings.TrimSpace(m[1])
		}
	}
	rx, tx := 0, 0
	if m := netshRxRe.FindStringSubmatch(text); len(m) == 2 {
		rx, _ = strconv.Atoi(strings.Split(m[1], ".")[0])
	}
	if m := netshTxRe.FindStringSubmatch(text); len(m) == 2 {
		tx, _ = strconv.Atoi(strings.Split(m[1], ".")[0])
	}
	if tx > 0 {
		w.LinkSpeedMbps = tx
	} else if rx > 0 {
		w.LinkSpeedMbps = rx
	}
	if m := netshChanRe.FindStringSubmatch(text); len(m) == 2 {
		if ch, err := strconv.Atoi(m[1]); err == nil {
			switch {
			case ch <= 14:
				w.Band = "2.4GHz"
				w.FrequencyMHz = 2407 + ch*5
			case ch <= 177:
				w.Band = "5GHz"
				w.FrequencyMHz = 5000 + ch*5
			default:
				w.Band = "6GHz"
				w.FrequencyMHz = 5950 + ch*5
			}
		}
	}
	if w.SSID == "" && w.SignalPct == 0 && w.LinkSpeedMbps == 0 {
		return nil
	}
	return w
}
