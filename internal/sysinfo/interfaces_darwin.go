//go:build darwin

package sysinfo

import (
	"context"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func platformInterfaces(ctx context.Context) []InterfaceInfo {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	ports := darwinHardwarePorts(ctx)
	wifiInfo := darwinWiFiInfo(ctx)
	out := make([]InterfaceInfo, 0, len(ifs))
	for _, ifi := range ifs {
		info := InterfaceInfo{
			Name:         ifi.Name,
			HardwareAddr: ifi.HardwareAddr.String(),
			MTU:          ifi.MTU,
			Up:           ifi.Flags&net.FlagUp != 0,
		}
		if addrs, err := ifi.Addrs(); err == nil {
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
		desc := ports[ifi.Name]
		info.Description = desc
		lowerDesc := strings.ToLower(desc)
		lowerName := strings.ToLower(ifi.Name)
		switch {
		case ifi.Flags&net.FlagLoopback != 0 || ifi.Name == "lo0":
			info.Type = "loopback"
		case isTUNName(ifi.Name) || strings.Contains(lowerDesc, "vpn") || strings.Contains(lowerDesc, "tun") || strings.Contains(lowerDesc, "utun"):
			info.Type = "tun"
			info.IsTUN = true
			info.IsVirtual = true
		case strings.Contains(lowerDesc, "wi-fi") || strings.Contains(lowerDesc, "wifi") || strings.HasPrefix(lowerName, "en") && wifiInfo != nil:
			info.Type = "wifi"
			if wifiInfo != nil {
				copy := *wifiInfo
				info.Wireless = &copy
				if copy.LinkSpeedMbps > 0 {
					info.SpeedMbps = copy.LinkSpeedMbps
				}
			}
		case strings.Contains(lowerName, "bridge") || strings.Contains(lowerName, "utun") || strings.Contains(lowerName, "awdl") || strings.Contains(lowerName, "llw"):
			info.Type = "virtual"
			info.IsVirtual = true
		case strings.Contains(lowerDesc, "ethernet") || strings.HasPrefix(lowerName, "en"):
			info.Type = "ethernet"
			info.SpeedMbps = darwinMediaSpeed(ctx, ifi.Name)
		default:
			info.Type = "other"
		}
		out = append(out, info)
	}
	return out
}

func darwinHardwarePorts(ctx context.Context) map[string]string {
	out, err := runCommand(ctx, 2*time.Second, "networksetup", "-listallhardwareports")
	if err != nil {
		return nil
	}
	ports := map[string]string{}
	var current string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Hardware Port:") {
			current = strings.TrimSpace(strings.TrimPrefix(line, "Hardware Port:"))
		} else if strings.HasPrefix(line, "Device:") && current != "" {
			ports[strings.TrimSpace(strings.TrimPrefix(line, "Device:"))] = current
			current = ""
		}
	}
	return ports
}

var ifconfigMediaRe = regexp.MustCompile(`media:\s*(?:autoselect\s*\()?([0-9]+)(?:baseT|GBASE|base)`)

func darwinMediaSpeed(ctx context.Context, name string) int {
	out, err := runCommand(ctx, 2*time.Second, "ifconfig", name)
	if err != nil {
		return 0
	}
	m := ifconfigMediaRe.FindStringSubmatch(string(out))
	if len(m) == 2 {
		if v, err := strconv.Atoi(m[1]); err == nil {
			return v
		}
	}
	return 0
}

var (
	spSSIDRe    = regexp.MustCompile(`(?m)^\s*SSID:\s*(.+?)\s*$`)
	spSignalRe  = regexp.MustCompile(`(?m)Signal\s*/\s*Noise:\s*(-?\d+)`)
	spPHYRe     = regexp.MustCompile(`(?m)PHY Mode:\s*(.+?)\s*$`)
	spChannelRe = regexp.MustCompile(`(?m)Channel:\s*(\d+)(?:\s*\((\d+)\s*GHz\))?`)
	spRateRe    = regexp.MustCompile(`(?m)Transmit Rate:\s*([0-9]+)`)
)

func darwinWiFiInfo(ctx context.Context) *WirelessInfo {
	out, err := runCommand(ctx, 3*time.Second, "system_profiler", "SPAirPortDataType")
	if err != nil {
		return nil
	}
	text := string(out)
	w := &WirelessInfo{}
	if m := spSSIDRe.FindStringSubmatch(text); len(m) == 2 {
		w.SSID = strings.TrimSpace(m[1])
	}
	if m := spSignalRe.FindStringSubmatch(text); len(m) == 2 {
		if v, err := strconv.Atoi(m[1]); err == nil {
			w.SignalDBm = v
			w.SignalPct = signalPctFromDBm(v)
		}
	}
	if m := spPHYRe.FindStringSubmatch(text); len(m) == 2 {
		phy := strings.ToLower(m[1])
		switch {
		case strings.Contains(phy, "ax"):
			w.Standard = "Wi-Fi 6/6E"
		case strings.Contains(phy, "ac"):
			w.Standard = "Wi-Fi 5"
		case strings.Contains(phy, "n"):
			w.Standard = "Wi-Fi 4"
		}
	}
	if m := spChannelRe.FindStringSubmatch(text); len(m) >= 2 {
		if ch, err := strconv.Atoi(m[1]); err == nil {
			if ch >= 1 && ch <= 14 {
				w.Band = "2.4GHz"
				w.FrequencyMHz = 2407 + ch*5
			} else if ch >= 32 && ch <= 177 {
				w.Band = "5GHz"
				w.FrequencyMHz = 5000 + ch*5
			} else if ch >= 181 {
				w.Band = "6GHz"
				w.FrequencyMHz = 5950 + ch*5
			}
		}
	}
	if m := spRateRe.FindStringSubmatch(text); len(m) == 2 {
		if v, err := strconv.Atoi(m[1]); err == nil {
			w.LinkSpeedMbps = v
		}
	}
	if w.SSID == "" && w.SignalDBm == 0 && w.LinkSpeedMbps == 0 {
		return nil
	}
	return w
}
