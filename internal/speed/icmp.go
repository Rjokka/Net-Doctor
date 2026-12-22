package speed

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

const (
	// icmpProtocolNumber 是 ICMP 协议号（iana.ProtocolICMP）。
	icmpProtocolNumber = 1
	icmpEchoData       = "netdoctor"
)

// errICMPUnavailable 表示当前进程/系统无法创建 ICMP 套接字（如权限不足或禁用了非特权 ping socket）。
var errICMPUnavailable = errors.New("ICMP 探测不可用")

// probeICMP 向 host 发送一次 ICMP Echo 并等待回显，返回 RTT。
// 先尝试非特权 UDP ping socket（Linux/macOS），失败后再尝试原始 ICMP socket。
func probeICMP(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
	ipaddr, err := net.ResolveIPAddr("ip4", host)
	if err != nil {
		return 0, fmt.Errorf("解析 ICMP 目标 %s 失败: %w", host, err)
	}
	if ipaddr.IP == nil || ipaddr.IP.To4() == nil {
		return 0, fmt.Errorf("ICMP 目标 %s 不是 IPv4 地址", host)
	}

	rtt, err := icmpEchoOnce(ctx, "udp4", ipaddr, timeout)
	if err == nil {
		return rtt, nil
	}
	if !errors.Is(err, errICMPUnavailable) {
		// 套接字可用但探测失败（超时/取消等），无需再试原始套接字。
		return 0, err
	}

	rtt, err2 := icmpEchoOnce(ctx, "ip4:icmp", ipaddr, timeout)
	if err2 == nil {
		return rtt, nil
	}
	return 0, fmt.Errorf("%w（非特权 ping socket: %v；原始 ICMP socket: %v）", errICMPUnavailable, err, err2)
}

func icmpEchoOnce(ctx context.Context, network string, dst *net.IPAddr, timeout time.Duration) (time.Duration, error) {
	conn, err := icmp.ListenPacket(network, "0.0.0.0")
	if err != nil {
		return 0, fmt.Errorf("%w: %v", errICMPUnavailable, err)
	}
	defer conn.Close()

	// 上下文取消时唤醒阻塞的 ReadFrom。
	stop := context.AfterFunc(ctx, func() {
		_ = conn.SetDeadline(time.Now())
	})
	defer stop()

	id := os.Getpid() & 0xffff
	seq := int(time.Now().UnixNano() & 0xffff)
	msg := &icmp.Message{
		Type: ipv4.ICMPTypeEcho,
		Code: 0,
		Body: &icmp.Echo{
			ID:   id,
			Seq:  seq,
			Data: []byte(icmpEchoData),
		},
	}
	payload, err := msg.Marshal(nil)
	if err != nil {
		return 0, fmt.Errorf("构造 ICMP 报文失败: %w", err)
	}

	var addr net.Addr = dst
	if network == "udp4" {
		addr = &net.UDPAddr{IP: dst.IP}
	}

	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return 0, fmt.Errorf("设置 ICMP 超时失败: %w", err)
	}

	start := time.Now()
	if _, err := conn.WriteTo(payload, addr); err != nil {
		return 0, fmt.Errorf("发送 ICMP 回显失败: %w", err)
	}

	buf := make([]byte, 1500)
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n, _, err := conn.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return 0, ctx.Err()
			}
			return 0, fmt.Errorf("等待 ICMP 回显失败: %w", err)
		}
		data := buf[:n]
		if network == "ip4:icmp" && n >= 20 {
			// 原始 ICMP socket 收到的数据包含 IPv4 头，需要剥离。
			hdrLen := int(data[0]&0x0f) * 4
			if hdrLen >= 20 && hdrLen <= n {
				data = data[hdrLen:]
			}
		}
		parsed, err := icmp.ParseMessage(icmpProtocolNumber, data)
		if err != nil {
			continue
		}
		if parsed.Type != ipv4.ICMPTypeEchoReply {
			continue
		}
		echo, ok := parsed.Body.(*icmp.Echo)
		if !ok || echo.Seq != seq {
			continue
		}
		// 非特权 ping socket 的标识符可能被内核改写，因此仅在原始套接字下校验 ID。
		if network == "ip4:icmp" && echo.ID != id {
			continue
		}
		return time.Since(start), nil
	}
}
