package main

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

var errUnexpectedDNS = errors.New("unexpected DNS response")

// Each exchange has a new question and ID so a delayed answer cannot satisfy
// the next control. No OS resolver, local cache or HTTP proxy is involved.
func exchangeGuardDNS(c net.Conn, tcp bool) error {
	var seed [10]byte
	if _, e := rand.Read(seed[:]); e != nil {
		return e
	}
	q := []byte{seed[0], seed[1], 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 16}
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

func openGuardDNS(t *testing.T, server string, src net.IP) guardDNSFlows {
	t.Helper()
	var flows guardDNSFlows
	for _, network := range []string{"udp4", "tcp4"} {
		dial := net.Dialer{Timeout: 4 * time.Second, LocalAddr: &net.UDPAddr{IP: src}}
		tcp := network == "tcp4"
		if tcp {
			dial.LocalAddr = &net.TCPAddr{IP: src}
		}
		conn, e := dial.Dial(network, net.JoinHostPort(server, "53"))
		if e != nil {
			t.Fatalf("physical %s DNS baseline unavailable: %v", network, e)
		}
		t.Cleanup(func() { conn.Close() })
		if e = exchangeGuardDNS(conn, tcp); e != nil {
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
		err := exchangeGuardDNS(flow.c, flow.tcp)
		if err == nil || errors.Is(err, errUnexpectedDNS) {
			t.Fatalf("%s: pre-existing physical %s DNS socket received a reply", phase, flow.c.LocalAddr().Network())
		}
		var op *net.OpError
		if !errors.As(err, &op) && !errors.Is(err, io.EOF) {
			t.Fatalf("%s: indeterminate DNS result: %v", phase, err)
		}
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
