//go:build !windows

package ping

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
	"golang.org/x/net/ipv6"
)

func probe(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
	ip, err := resolveTargetIP(ctx, host)
	if err != nil {
		return 0, err
	}
	ipv4Addr := ip.To4() != nil
	var networks []string
	listenAddress := "::"
	if ipv4Addr {
		networks = []string{"udp4", "ip4:icmp"}
		listenAddress = "0.0.0.0"
	} else {
		networks = []string{"udp6", "ip6:ipv6-icmp"}
	}
	var conn *icmp.PacketConn
	var network string
	var listenErr error
	for _, candidate := range networks {
		conn, listenErr = icmp.ListenPacket(candidate, listenAddress)
		if listenErr == nil {
			network = candidate
			break
		}
	}
	if conn == nil {
		return 0, fmt.Errorf("创建 ICMP 连接失败: %v", listenErr)
	}
	defer conn.Close()
	deadline := time.Now().Add(timeout)
	if contextDeadline, ok := ctx.Deadline(); ok && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	_ = conn.SetDeadline(deadline)

	id := os.Getpid() & 0xffff
	sequence := 1
	messageType := icmp.Type(ipv4.ICMPTypeEcho)
	protocol := 1
	destination := net.Addr(&net.IPAddr{IP: ip})
	if !ipv4Addr {
		messageType = ipv6.ICMPTypeEchoRequest
		protocol = 58
	} else if network == "udp4" {
		destination = &net.UDPAddr{IP: ip}
	}
	if !ipv4Addr && network == "udp6" {
		destination = &net.UDPAddr{IP: ip}
	}
	message := icmp.Message{
		Type: messageType,
		Code: 0,
		Body: &icmp.Echo{ID: id, Seq: sequence, Data: probePayload},
	}
	payload, err := message.Marshal(nil)
	if err != nil {
		return 0, fmt.Errorf("构造 ICMP 请求失败: %v", err)
	}
	start := time.Now()
	if _, err := conn.WriteTo(payload, destination); err != nil {
		return 0, fmt.Errorf("发送 ICMP 请求失败: %v", err)
	}
	buffer := make([]byte, 1500)
	for {
		count, _, err := conn.ReadFrom(buffer)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				return 0, fmt.Errorf("ICMP 请求超时")
			}
			return 0, fmt.Errorf("读取 ICMP 回复失败: %v", err)
		}
		reply, err := icmp.ParseMessage(protocol, buffer[:count])
		if err != nil || reply.Type == nil {
			continue
		}
		echo, ok := reply.Body.(*icmp.Echo)
		if !ok || echo.Seq != sequence {
			continue
		}
		if ipv4Addr {
			if reply.Type != ipv4.ICMPTypeEchoReply {
				continue
			}
		} else if reply.Type != ipv6.ICMPTypeEchoReply {
			continue
		}
		if network == "ip4:icmp" && echo.ID != id {
			continue
		}
		rtt := time.Since(start)
		if rtt < 0 {
			rtt = 0
		}
		return rtt, nil
	}
}
