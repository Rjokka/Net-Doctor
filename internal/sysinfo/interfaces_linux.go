//go:build linux

package sysinfo

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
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

		sysDir := filepath.Join("/sys/class/net", ifi.Name)
		if speed := readSysInt(filepath.Join(sysDir, "speed")); speed > 0 {
			info.SpeedMbps = speed
		}

		isLoopback := ifi.Flags&net.FlagLoopback != 0 || ifi.Name == "lo"
		_, hasDevice := os.Stat(filepath.Join(sysDir, "device"))
		_, hasWireless := os.Stat(filepath.Join(sysDir, "wireless"))
		_, hasTunFlags := os.Stat(filepath.Join(sysDir, "tun_flags"))

		switch {
		case isLoopback:
			info.Type = "loopback"
		case hasTunFlags == nil || isTUNName(ifi.Name):
			info.Type = "tun"
			info.IsTUN = true
			info.IsVirtual = true
		case hasWireless == nil || isWirelessName(ifi.Name):
			info.Type = "wifi"
			if w := linuxWirelessInfo(ctx, ifi.Name); w != nil {
				info.Wireless = w
				if w.LinkSpeedMbps > 0 {
					info.SpeedMbps = w.LinkSpeedMbps
				}
			}
		case hasDevice != nil || isVirtualName(ifi.Name):
			info.Type = "virtual"
			info.IsVirtual = true
		default:
			info.Type = "ethernet"
		}
		out = append(out, info)
	}
	return out
}

func readSysInt(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || v < 0 {
		return 0
	}
	return v
}

var (
	iwSSIDRe    = regexp.MustCompile(`(?m)^\s*SSID:\s*(.+?)\s*$`)
	iwFreqRe    = regexp.MustCompile(`(?m)^\s*freq:\s*(\d+)`)
	iwSignalRe  = regexp.MustCompile(`(?m)^\s*signal:\s*(-?\d+)\s*dBm`)
	iwBitrateRe = regexp.MustCompile(`(?m)^\s*tx bitrate:\s*([0-9.]+)\s*MBit/s(.*)$`)
)

func linuxWirelessInfo(ctx context.Context, name string) *WirelessInfo {
	out, err := runCommand(ctx, 2*time.Second, "iw", "dev", name, "link")
	if err == nil {
		if w := parseIwLink(string(out)); w != nil {
			return w
		}
	}
	// 回退：/proc/net/wireless 仅提供信号强度
	if data, err := os.ReadFile("/proc/net/wireless"); err == nil {
		if w := parseProcNetWireless(string(data), name); w != nil {
			return w
		}
	}
	return nil
}

// parseIwLink 解析 `iw dev <if> link` 输出。
func parseIwLink(out string) *WirelessInfo {
	if !strings.Contains(out, "Connected to") && !strings.Contains(out, "SSID:") {
		return nil
	}
	w := &WirelessInfo{}
	if m := iwSSIDRe.FindStringSubmatch(out); len(m) == 2 {
		w.SSID = strings.TrimSpace(m[1])
	}
	if m := iwFreqRe.FindStringSubmatch(out); len(m) == 2 {
		if freq, err := strconv.Atoi(m[1]); err == nil {
			w.FrequencyMHz = freq
			w.Band = bandFromFreq(freq)
		}
	}
	if m := iwSignalRe.FindStringSubmatch(out); len(m) == 2 {
		if dbm, err := strconv.Atoi(m[1]); err == nil {
			w.SignalDBm = dbm
			w.SignalPct = signalPctFromDBm(dbm)
		}
	}
	if m := iwBitrateRe.FindStringSubmatch(out); len(m) == 3 {
		if mbps, err := strconv.ParseFloat(m[1], 64); err == nil {
			w.LinkSpeedMbps = int(mbps + 0.5)
		}
		w.Standard = standardFromPHY(m[2], w.Band)
	}
	if w.Standard == "" {
		w.Standard = standardFromFreq(w.FrequencyMHz)
	}
	if w.SSID == "" && w.SignalDBm == 0 && w.LinkSpeedMbps == 0 {
		return nil
	}
	return w
}

func parseProcNetWireless(data, name string) *WirelessInfo {
	scanner := bufio.NewScanner(strings.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, name+":") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, name+":"))
		fields := strings.Fields(rest)
		// 格式: status link level noise ...
		if len(fields) < 3 {
			return nil
		}
		level, err := strconv.ParseFloat(strings.TrimSuffix(fields[2], "."), 64)
		if err != nil {
			return nil
		}
		w := &WirelessInfo{SignalDBm: int(level)}
		w.SignalPct = signalPctFromDBm(w.SignalDBm)
		if q, err := strconv.ParseFloat(strings.TrimSuffix(fields[1], "."), 64); err == nil && q >= 0 && q <= 100 {
			w.SignalPct = int(q + 0.5)
		}
		return w
	}
	return nil
}
