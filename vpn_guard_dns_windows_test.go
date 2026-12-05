package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"
)

const windowsUnicastIF = 31

var errUnexpectedDNS = errors.New("unexpected DNS response")

// Each exchange has a new question and ID so a delayed answer cannot satisfy
// the next control. No OS resolver, local cache or HTTP proxy is involved.
func exchangeGuardDNS(c net.Conn, tcp bool, marker string) error {
	var seed [10]byte
	if _, e := rand.Read(seed[:]); e != nil {
		return e
	}
	transport := "-udp"
	if tcp {
		transport = "-tcp"
	}
	label := "nx-" + marker + transport
	q := []byte{seed[0], seed[1], 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, byte(len(label))}
	q = append(q, label...)
	q = append(q, 16)
	q = append(q, hex.EncodeToString(seed[2:])...)
	q = append(q, 7, 'i', 'n', 'v', 'a', 'l', 'i', 'd', 0, 0, 1, 0, 1)
	if e := c.SetDeadline(time.Now().Add(2 * time.Second)); e != nil {
		return e
	}
	body := q
	if tcp {
		body = append([]byte{0, byte(len(q))}, q...)
	}
	if _, e := c.Write(body); e != nil {
		return e
	}
	var answer []byte
	if tcp {
		var size [2]byte
		if _, e := io.ReadFull(c, size[:]); e != nil {
			return e
		}
		answer = make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, e := io.ReadFull(c, answer); e != nil {
			return e
		}
	} else {
		var buf [4096]byte
		n, e := c.Read(buf[:])
		if e != nil {
			return e
		}
		answer = buf[:n]
	}
	if len(answer) < len(q) || answer[2]&0x80 == 0 || !bytes.Equal(answer[:2], q[:2]) || !bytes.Equal(answer[12:len(q)], q[12:]) {
		return errUnexpectedDNS
	}
	return nil
}

type guardDNSFlows struct{ tcp, udp net.Conn }

// Winsock expects the IPv4 IP_UNICAST_IF index in network byte order.
// A source address alone can still follow a different best route on Windows.
func physicalDNSDialer(t *testing.T, src net.IP, tcp bool) net.Dialer {
	t.Helper()
	adapters, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, nic := range adapters {
		addresses, err := nic.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err != nil || !ip.Equal(src) {
				continue
			}
			index := int(bits.ReverseBytes32(uint32(nic.Index)))
			d := net.Dialer{Timeout: 3 * time.Second, LocalAddr: &net.UDPAddr{IP: src}}
			if tcp {
				d.LocalAddr = &net.TCPAddr{IP: src}
			}
			d.Control = func(_, _ string, conn syscall.RawConn) error {
				var setErr error
				err := conn.Control(func(fd uintptr) {
					setErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, windowsUnicastIF, index)
				})
				if err != nil {
					return err
				}
				if setErr != nil {
					t.Errorf("cannot pin DNS socket to physical interface: %v", setErr)
				}
				return setErr
			}
			return d
		}
	}
	t.Fatal("physical test interface unavailable")
	return net.Dialer{}
}

// Winsock takes an IPv6 interface index in host byte order. As in PR #23,
// take it from Windows IPv6 metadata rather than Go's IPv4-preferred Index.
func retryIPv6DNSDialer(t *testing.T, index int) net.Dialer {
	t.Helper()
	return net.Dialer{
		Timeout:   3 * time.Second,
		LocalAddr: &net.UDPAddr{IP: net.ParseIP("fd23:4e58:53::1")},
		Control: func(_, _ string, conn syscall.RawConn) error {
			var setErr error
			if err := conn.Control(func(fd uintptr) {
				setErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IPV6, windowsUnicastIF, index)
			}); err != nil {
				return err
			}
			return setErr
		},
	}
}

func openGuardDNS(t *testing.T, server string, src net.IP, marker string) guardDNSFlows {
	t.Helper()
	var flows guardDNSFlows
	for _, network := range []string{"udp4", "tcp4"} {
		tcp := network == "tcp4"
		dial := physicalDNSDialer(t, src, tcp)
		conn, e := dial.Dial(network, net.JoinHostPort(server, "53"))
		if e != nil {
			t.Fatalf("physical %s DNS baseline unavailable: %v", network, e)
		}
		t.Cleanup(func() { conn.Close() })
		if e = exchangeGuardDNS(conn, tcp, marker); e != nil {
			t.Fatalf("physical %s DNS control failed: %v", network, e)
		}
		if tcp {
			flows.tcp = conn
		} else {
			flows.udp = conn
		}
	}
	return flows
}
func (flows guardDNSFlows) requireBlocked(t *testing.T, phase string) {
	t.Helper()
	for _, flow := range []struct {
		c   net.Conn
		tcp bool
	}{{flows.udp, false}, {flows.tcp, true}} {
		requireDNSDenial(t, phase, flow.c.LocalAddr().Network(), exchangeGuardDNS(flow.c, flow.tcp, phase))
	}
}
func requireDNSDenial(t *testing.T, phase, network string, err error) {
	t.Helper()
	if err == nil || errors.Is(err, errUnexpectedDNS) {
		t.Fatalf("%s: physical %s DNS socket received a reply", phase, network)
	}
	var op *net.OpError
	if !errors.As(err, &op) && !errors.Is(err, io.EOF) {
		t.Fatalf("%s: indeterminate DNS result: %v", phase, err)
	}
}
func checkNewPhysicalDNSBlocked(t *testing.T, phase, server string, src net.IP) {
	t.Helper()
	for _, network := range []string{"udp4", "tcp4"} {
		tcp := network == "tcp4"
		d := physicalDNSDialer(t, src, tcp)
		c, err := d.Dial(network, net.JoinHostPort(server, "53"))
		if err == nil {
			err = exchangeGuardDNS(c, tcp, phase)
			c.Close()
		}
		requireDNSDenial(t, phase, network, err)
	}
}

func guardResolver(t *testing.T, src net.IP) string {
	t.Helper()
	script := fmt.Sprintf("$ErrorActionPreference='Stop'; $nic=Get-NetIPAddress -AddressFamily IPv4 -IPAddress '%s'; $dns=(Get-DnsClientServerAddress -AddressFamily IPv4 -InterfaceIndex $nic.InterfaceIndex).ServerAddresses; [Console]::Write(@($dns)[0])", src.String())
	raw, e := routePowerShell(script)
	ip := net.ParseIP(strings.TrimSpace(string(raw)))
	if e != nil || ip == nil || ip.To4() == nil || ip.IsLoopback() {
		t.Fatal("no upstream IPv4 DNS resolver on the test uplink")
	}
	return ip.String()
}
