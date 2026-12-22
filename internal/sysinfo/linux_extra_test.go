//go:build linux

package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseIwLink(t *testing.T) {
	out := `Connected to aa:bb:cc:dd:ee:ff (on wlan0)
	SSID: MyWiFi
	freq: 5180
	signal: -45 dBm
	tx bitrate: 866.7 MBit/s VHT-MCS 9 80MHz VHT-NSS 2
`
	w := parseIwLink(out)
	if w == nil {
		t.Fatal("parseIwLink 返回 nil")
	}
	if w.SSID != "MyWiFi" || w.SignalDBm != -45 || w.LinkSpeedMbps != 867 || w.Band != "5GHz" || w.FrequencyMHz != 5180 || w.Standard != "Wi-Fi 5" {
		t.Errorf("解析结果异常: %+v", w)
	}
	if w.SignalPct != 100 {
		t.Errorf("SignalPct = %d, want 100", w.SignalPct)
	}
	if parseIwLink("Not connected.") != nil {
		t.Error("未连接时应返回 nil")
	}
}

func TestParseProcNetWireless(t *testing.T) {
	data := `Inter-| sta-|   Quality        |   Discarded packets               | Missed | WE
 face | tus | link level noise |  nwid crypt  frag retry misc   | beacon | status
 wlan0: 0000   70.  -40.  -90.        0    0    0    0    0        0
`
	w := parseProcNetWireless(data, "wlan0")
	if w == nil {
		t.Fatal("parseProcNetWireless 返回 nil")
	}
	if w.SignalDBm != -40 || w.SignalPct != 70 {
		t.Errorf("解析结果异常: %+v", w)
	}
	if parseProcNetWireless(data, "eth0") != nil {
		t.Error("不存在的接口应返回 nil")
	}
}

func TestParseProcNetTCPFiles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "tcp")
	content := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 12345 1 0 100 0 0 10 0
   1: 0100007F:1F91 0100007F:1F90 01 00000000:00000000 00:00000000 00000000  1000        0 12346 1 0 100 0 0 10 0
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	states, inodes, err := parseProcNetTCPFiles([]string{p, filepath.Join(dir, "missing")})
	if err != nil {
		t.Fatal(err)
	}
	if states["LISTEN"] != 1 || states["ESTABLISHED"] != 1 {
		t.Errorf("states = %v", states)
	}
	if len(inodes) != 2 || inodes[0] != "12345" || inodes[1] != "12346" {
		t.Errorf("inodes = %v", inodes)
	}
	if _, _, err := parseProcNetTCPFiles([]string{filepath.Join(dir, "none")}); err == nil {
		t.Error("无文件时应返回错误")
	}
}
