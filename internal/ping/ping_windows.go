//go:build windows

package ping

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

type ipOptionInformation struct {
	TTL         uint8
	TOS         uint8
	Flags       uint8
	OptionsSize uint8
	OptionsData uintptr
}

type icmpEchoReply struct {
	Address       uint32
	Status        uint32
	RoundTripTime uint32
	DataSize      uint16
	Reserved      uint16
	Data          uintptr
	Options       ipOptionInformation
}

var (
	iphlpapi          = syscall.NewLazyDLL("iphlpapi.dll")
	procIcmpCreate    = iphlpapi.NewProc("IcmpCreateFile")
	procIcmp6Create   = iphlpapi.NewProc("Icmp6CreateFile")
	procIcmpClose     = iphlpapi.NewProc("IcmpCloseHandle")
	procIcmpSendEcho  = iphlpapi.NewProc("IcmpSendEcho")
	procIcmp6SendEcho = iphlpapi.NewProc("Icmp6SendEcho2")
	afInet6           = uint16(23)
)

func probe(ctx context.Context, host string, timeout time.Duration) (time.Duration, error) {
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ip, err := resolveTargetIP(lookupCtx, host)
	if err != nil {
		return 0, err
	}
	timeoutMs := uint32(timeout / time.Millisecond)
	if timeoutMs == 0 {
		timeoutMs = 1
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		return probeIPv4(ipv4, timeoutMs)
	}
	if ipv6 := ip.To16(); ipv6 != nil {
		return probeIPv6(ipv6, timeoutMs)
	}
	return 0, fmt.Errorf("目标地址无效")
}

func probeIPv4(ip net.IP, timeoutMs uint32) (time.Duration, error) {
	handle, _, callErr := procIcmpCreate.Call()
	if handle == 0 || handle == ^uintptr(0) {
		return 0, fmt.Errorf("创建 ICMP 句柄失败: %v", callErr)
	}
	defer procIcmpClose.Call(handle)

	destination := binary.LittleEndian.Uint32(ip)
	replyBuffer := make([]byte, 512+len(probePayload))
	runtime.KeepAlive(probePayload)
	count, _, callErr := procIcmpSendEcho.Call(
		handle,
		uintptr(destination),
		uintptr(unsafe.Pointer(&probePayload[0])),
		uintptr(len(probePayload)),
		0,
		uintptr(unsafe.Pointer(&replyBuffer[0])),
		uintptr(len(replyBuffer)),
		uintptr(timeoutMs),
	)
	runtime.KeepAlive(replyBuffer)
	if count == 0 {
		return 0, icmpCallError(callErr)
	}
	reply := (*icmpEchoReply)(unsafe.Pointer(&replyBuffer[0]))
	if reply.Status != 0 {
		return 0, fmt.Errorf("%s", statusMessage(reply.Status))
	}
	return time.Duration(reply.RoundTripTime) * time.Millisecond, nil
}

func probeIPv6(ip net.IP, timeoutMs uint32) (time.Duration, error) {
	handle, _, callErr := procIcmp6Create.Call()
	if handle == 0 || handle == ^uintptr(0) {
		return 0, fmt.Errorf("创建 ICMPv6 句柄失败: %v", callErr)
	}
	defer procIcmpClose.Call(handle)

	source := make([]byte, 28)
	binary.LittleEndian.PutUint16(source[0:2], afInet6)
	destination := make([]byte, 28)
	binary.LittleEndian.PutUint16(destination[0:2], afInet6)
	copy(destination[8:24], ip.To16())

	replyBuffer := make([]byte, 256+len(probePayload))
	runtime.KeepAlive(probePayload)
	count, _, callErr := procIcmp6SendEcho.Call(
		handle,
		0,
		0,
		0,
		uintptr(unsafe.Pointer(&source[0])),
		uintptr(unsafe.Pointer(&destination[0])),
		uintptr(unsafe.Pointer(&probePayload[0])),
		uintptr(len(probePayload)),
		0,
		uintptr(unsafe.Pointer(&replyBuffer[0])),
		uintptr(len(replyBuffer)),
		uintptr(timeoutMs),
	)
	runtime.KeepAlive(replyBuffer)
	runtime.KeepAlive(source)
	runtime.KeepAlive(destination)
	if count == 0 {
		return 0, icmpCallError(callErr)
	}
	// ICMPV6_ECHO_REPLY_LH is packed: IPV6_ADDRESS_EX (26 bytes) + Status + RTT.
	if len(replyBuffer) < 34 {
		return 0, fmt.Errorf("ICMPv6 回复缓冲区过小")
	}
	status := binary.LittleEndian.Uint32(replyBuffer[26:30])
	if status != 0 {
		return 0, fmt.Errorf("%s", statusMessage(status))
	}
	roundTrip := binary.LittleEndian.Uint32(replyBuffer[30:34])
	return time.Duration(roundTrip) * time.Millisecond, nil
}

func icmpCallError(err error) error {
	if errno, ok := err.(syscall.Errno); ok {
		if errno == 0 {
			return fmt.Errorf("ICMP 请求超时")
		}
		if message := statusMessage(uint32(errno)); message != "" {
			if errno == 11010 || errno == 11002 || errno == 11003 || errno == 11018 {
				return fmt.Errorf("%s", message)
			}
		}
	}
	return fmt.Errorf("ICMP 请求失败: %v", err)
}
