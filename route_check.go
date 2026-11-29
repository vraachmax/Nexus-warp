package main

import (
	"context"
	"errors"
	"net"
	"time"
)

// UDP connect selects a source address using the Windows routing table; no datagram is sent.
func verifyWindowsRoute(ctx context.Context) error {
	deadline := time.NewTimer(12 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	reason := "Windows ещё не создала адаптер NexusVPN"
	for {
		adapter, err := net.InterfaceByName("NexusVPN")
		if err == nil && adapter.Flags&net.FlagUp != 0 {
			reason = "Маршрут Windows к внешней сети проходит через другой адаптер"
			addrs, _ := adapter.Addrs()
			conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(9, 9, 9, 9), Port: 443})
			if err == nil {
				selected := conn.LocalAddr().(*net.UDPAddr).IP
				conn.Close()
				for _, addr := range addrs {
					ip, _, e := net.ParseCIDR(addr.String())
					if e == nil && ip.Equal(selected) {
						return nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New(reason)
		case <-ticker.C:
		}
	}
}
