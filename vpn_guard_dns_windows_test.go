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
	"strconv"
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
		if n, e := io.ReadFull(c, size[:]); e != nil {
			if n > 0 {
				return errUnexpectedDNS
			}
			return e
		}
		answer = make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, e := io.ReadFull(c, answer); e != nil {
			return fmt.Errorf("%w: %v", errUnexpectedDNS, e)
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

type guardDNSUplink struct {
	source net.IP
	server net.IP
	index  int
	family string
}

func (u guardDNSUplink) dial(t *testing.T, transport string) (net.Conn, error) {
	t.Helper()
	// Winsock takes a network-order index for IPv4 and a host-order
	// index for IPv6. Go's Interface.Index on Windows is the IPv4
	// index when both are present, so the IPv6 caller supplies its own.
	level := syscall.IPPROTO_IPV6
	index := u.index
	if u.family == "4" {
		level = syscall.IPPROTO_IP
		index = int(bits.ReverseBytes32(uint32(index)))
	}
	d := net.Dialer{Timeout: 3 * time.Second, LocalAddr: &net.UDPAddr{IP: u.source}}
	if transport == "tcp" {
		d.LocalAddr = &net.TCPAddr{IP: u.source}
	}
	d.Control = func(_, _ string, conn syscall.RawConn) error {
		var setErr error
		err := conn.Control(func(fd uintptr) {
			setErr = syscall.SetsockoptInt(syscall.Handle(fd), level, windowsUnicastIF, index)
		})
		if err != nil {
			t.Errorf("socket control failed: %v", err)
			return err
		}
		if setErr != nil {
			t.Errorf("cannot pin %s%s DNS socket to uplink: %v", transport, u.family, setErr)
		}
		return setErr
	}
	return d.Dial(transport+u.family, net.JoinHostPort(u.server.String(), "53"))
}

func guardIPv4Uplink(t *testing.T, src net.IP) guardDNSUplink {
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
			if err == nil && ip.Equal(src) {
				return guardDNSUplink{source: src, server: guardResolver(t, src), index: nic.Index, family: "4"}
			}
		}
	}
	t.Fatal("physical IPv4 test interface unavailable")
	return guardDNSUplink{}
}

func guardIPv6Uplink(t *testing.T, server string) guardDNSUplink {
	t.Helper()
	peer := net.ParseIP(server)
	if peer == nil || peer.To4() != nil || peer[0] != 0xfd {
		t.Fatal("NEXUS_GUARD_DNS6_PEER must be the ULA (fd00::/8) of a separate controlled test peer")
	}
	script := fmt.Sprintf(`$ErrorActionPreference='Stop'
    $source=@(Find-NetRoute -RemoteIPAddress '%s' | Where-Object {$_.CimClass.CimClassName -eq 'MSFT_NetIPAddress'})
    if ($source.Count -ne 1 -or $source[0].InterfaceAlias -eq 'NexusVPN') {throw 'Expected one IPv6 uplink'}
    [Console]::Write(('{0} {1}' -f $source[0].IPAddress,$source[0].InterfaceIndex))`, peer)
	raw, err := routePowerShell(script)
	fields := strings.Fields(string(raw))
	if err != nil || len(fields) != 2 {
		t.Fatalf("cannot find IPv6 route to controlled DNS peer: %v", err)
	}
	src := net.ParseIP(fields[0])
	index, err := strconv.Atoi(fields[1])
	if src == nil || src.To4() != nil || !src.IsGlobalUnicast() || src.Equal(peer) || err != nil || index <= 0 {
		t.Fatal("expected a non-local peer reachable through a routed IPv6 uplink")
	}
	// Reject a peer address assigned to any local adapter, even if source
	// selection returned a different address from that same adapter.
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses {
		ip, _, _ := net.ParseCIDR(address.String())
		if peer.Equal(ip) {
			t.Fatal("controlled IPv6 peer must be on another host")
		}
	}
	return guardDNSUplink{source: src, server: peer, index: index, family: "6"}
}

func (u guardDNSUplink) open(t *testing.T, marker string) guardDNSFlows {
	t.Helper()
	var flows guardDNSFlows
	for _, transport := range []string{"udp", "tcp"} {
		tcp := transport == "tcp"
		conn, err := u.dial(t, transport)
		if err != nil {
			t.Fatalf("physical %s%s DNS baseline unavailable: %v", transport, u.family, err)
		}
		t.Cleanup(func() { conn.Close() })
		if err = exchangeGuardDNS(conn, tcp, marker); err != nil {
			t.Fatalf("physical %s%s DNS control failed: %v", transport, u.family, err)
		}
		if tcp {
			flows.tcp = conn
		} else {
			flows.udp = conn
		}
	}
	return flows
}

func (u guardDNSUplink) requireBlocked(t *testing.T, flows guardDNSFlows, phase string) {
	t.Helper()
	for _, flow := range []struct {
		transport string
		conn      net.Conn
	}{{"udp", flows.udp}, {"tcp", flows.tcp}} {
		network := flow.transport + u.family
		tcp := flow.transport == "tcp"
		requireDNSDenial(t, phase+" established", network, exchangeGuardDNS(flow.conn, tcp, phase))
		conn, err := u.dial(t, flow.transport)
		if err == nil {
			err = exchangeGuardDNS(conn, tcp, phase)
			conn.Close()
		}
		requireDNSDenial(t, phase+" new", network, err)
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

func guardResolver(t *testing.T, src net.IP) net.IP {
	t.Helper()
	script := fmt.Sprintf("$ErrorActionPreference='Stop'; $nic=Get-NetIPAddress -AddressFamily IPv4 -IPAddress '%s'; $dns=(Get-DnsClientServerAddress -AddressFamily IPv4 -InterfaceIndex $nic.InterfaceIndex).ServerAddresses; [Console]::Write(@($dns)[0])", src.String())
	raw, e := routePowerShell(script)
	ip := net.ParseIP(strings.TrimSpace(string(raw)))
	if e != nil || ip == nil || ip.To4() == nil || ip.IsLoopback() {
		t.Fatal("no upstream IPv4 DNS resolver on the test uplink")
	}
	return ip
}
