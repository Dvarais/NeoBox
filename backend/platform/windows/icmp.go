//go:build windows

package windows

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"NeoBox/backend/core"
)

var (
	iphlpapi            = windows.NewLazySystemDLL("iphlpapi.dll")
	procIcmpCreateFile  = iphlpapi.NewProc("IcmpCreateFile")
	procIcmpCloseHandle = iphlpapi.NewProc("IcmpCloseHandle")
	procIcmpSendEcho    = iphlpapi.NewProc("IcmpSendEcho")
)

type ipOptionInformation struct {
	TTL         uint8
	Tos         uint8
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

const icmpStatusSuccess = 0

type Prober struct{}

// Ping measures ICMP echo round-trip latency in milliseconds, or -1 if unreachable.
func (p *Prober) Ping(host string, timeout time.Duration) int {
	ip, err := resolveIPv4(host, timeout)
	if err != nil {
		return -1
	}

	handle, _, _ := procIcmpCreateFile.Call()
	if handle == uintptr(windows.InvalidHandle) || handle == 0 {
		return -1
	}
	defer procIcmpCloseHandle.Call(handle)

	request := make([]byte, 32)
	reply := make([]byte, unsafe.Sizeof(icmpEchoReply{})+uintptr(len(request))+64)

	replies, _, _ := procIcmpSendEcho.Call(
		handle,
		uintptr(binary.LittleEndian.Uint32(ip)),
		uintptr(unsafe.Pointer(&request[0])),
		uintptr(len(request)),
		0,
		uintptr(unsafe.Pointer(&reply[0])),
		uintptr(len(reply)),
		uintptr(timeout.Milliseconds()),
	)
	if replies == 0 {
		return -1
	}

	echo := (*icmpEchoReply)(unsafe.Pointer(&reply[0]))
	if echo.Status != icmpStatusSuccess {
		return -1
	}
	return int(echo.RoundTripTime)
}

func resolveIPv4(host string, timeout time.Duration) ([]byte, error) {
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return ip4, nil
		}
		return nil, errors.New("icmp: IPv6 hosts are not supported")
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	ips, err := core.ResolveHost(ctx, host)
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if ip4 := ip.To4(); ip4 != nil {
			return ip4, nil
		}
	}
	return nil, errors.New("icmp: host has no IPv4 address")
}
