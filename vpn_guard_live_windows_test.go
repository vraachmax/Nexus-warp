package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Opt-in only on a disposable Windows VM. Use the same probe implementation and
// connection lifecycle as the service, with a controlled HTTPS origin.
func TestProtectedRoundTrip(t *testing.T) {
	if os.Getenv("NEXUS_GUARD_LIVE") != "1" {
		t.Skip("requires disposable Windows runner")
	}
	for _, engine := range []string{"xray", "mihomo"} {
		t.Run(engine, func(t *testing.T) { checkProtectedRoundTrip(t, engine, false, "") })
	}
	t.Run("route-loss", func(t *testing.T) { checkProtectedRoundTrip(t, "xray", true, "") })
}
func TestGuardedReconnect(t *testing.T) {
	if os.Getenv("NEXUS_GUARD_LIVE") != "1" {
		t.Skip("requires disposable Windows runner")
	}
	for _, scenario := range []string{"success", "unavailable", "disconnect", "disconnect-in-flight", "disconnect-at-start", "pipe-status-disconnect"} {
		t.Run(scenario, func(t *testing.T) { checkProtectedRoundTrip(t, "xray", false, scenario) })
	}
}
func checkProtectedRoundTrip(t *testing.T, engine string, routeLoss bool, retryScenario string) {
	core, err := verifiedXrayCore()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ifaceConn, err := net.Dial("udp4", "192.0.2.1:443")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := ifaceConn.LocalAddr().(*net.UDPAddr).IP
	ifaceConn.Close()
	target := net.ParseIP("192.0.2.17")
	target6 := net.ParseIP("2001:db8::17")
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		t.Fatal(err)
	}
	cert := x509.Certificate{SerialNumber: serial, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{target, target6, endpoint}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile := filepath.Join(dir, "peer.pem"), filepath.Join(dir, "peer-key.pem")
	for path, block := range map[string]*pem.Block{certFile: {Type: "CERTIFICATE", Bytes: der}, keyFile: {Type: "EC PRIVATE KEY", Bytes: pk}} {
		if err = os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = exec.Command("certutil", "-addstore", "Root", certFile).Run(); err != nil {
		t.Fatal(err)
	}
	digest := sha1.Sum(der)
	t.Cleanup(func() {
		if err := exec.Command("certutil", "-delstore", "Root", hex.EncodeToString(digest[:])).Run(); err != nil {
			t.Error(err)
		}
	})
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		t.Fatal(err)
	}
	challenge := make([]byte, 24)
	if _, err = rand.Read(challenge); err != nil {
		t.Fatal(err)
	}
	nonce := hex.EncodeToString(challenge)
	var denyHealth atomic.Bool
	var rejectedHealth atomic.Int32
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			if denyHealth.Load() {
				rejectedHealth.Add(1)
				w.WriteHeader(503)
				return
			}
			w.WriteHeader(204)
			return
		}
		w.Header().Set("X-Nexus-Test", nonce)
		w.WriteHeader(200)
	}))
	origin.TLS = &tls.Config{Certificates: []tls.Certificate{pair}}
	origin.StartTLS()
	defer origin.Close()
	// UDP has its own port allocation and exclusion ranges on Windows.
	echo, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	var received, echoes atomic.Int32
	go func() {
		// Winsock reports WSAEMSGSIZE for oversized datagrams; consume the
		// whole message before comparing the test payload.
		var b [65535]byte
		for {
			n, addr, e := echo.ReadFrom(b[:])
			if e != nil {
				return
			}
			if hex.EncodeToString(b[:n]) != nonce {
				continue
			}
			received.Add(1)
			if _, err := echo.WriteTo(b[:n], addr); err == nil {
				echoes.Add(1)
			}
		}
	}()
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	// Xray's server-side Freedom outbound blocks loopback by default for
	// Trojan clients. Allow only the temporary HTTPS/UDP origin after redirect.
	fixtureOutbound := func(tag string, addr netip.AddrPort) map[string]any {
		ip := addr.Addr().Unmap().String()
		return map[string]any{
			"tag": tag, "protocol": "freedom", "sendThrough": ip,
			"settings": map[string]any{
				"redirect":   net.JoinHostPort(ip, fmt.Sprint(addr.Port())),
				"finalRules": []any{map[string]any{"action": "allow", "ip": []string{ip + "/32"}, "port": addr.Port()}},
			},
		}
	}
	peer := map[string]any{
		"log": map[string]string{"loglevel": "info"},
		"inbounds": []any{map[string]any{
			"listen": endpoint.String(), "port": port, "protocol": "trojan",
			"settings":       map[string]any{"clients": []any{map[string]string{"password": nonce}}},
			"streamSettings": map[string]any{"security": "tls", "tlsSettings": map[string]any{"certificates": []any{map[string]string{"certificateFile": certFile, "keyFile": keyFile}}}},
		}},
		"outbounds": []any{
			map[string]string{"tag": "discard", "protocol": "blackhole"},
			fixtureOutbound("https-origin", origin.Listener.Addr().(*net.TCPAddr).AddrPort()),
			fixtureOutbound("udp-origin", echo.LocalAddr().(*net.UDPAddr).AddrPort()),
		},
		"routing": map[string]any{"rules": []any{
			map[string]any{"type": "field", "ip": []string{target.String() + "/32", target6.String() + "/128"}, "network": "tcp", "port": 443, "outboundTag": "https-origin"},
			map[string]any{"type": "field", "ip": []string{target.String() + "/32", target6.String() + "/128"}, "network": "udp", "port": 18443, "outboundTag": "udp-origin"},
		}},
	}
	if engine == "mihomo" {
		socket, e := net.ListenUDP("udp4", &net.UDPAddr{IP: endpoint})
		if e != nil {
			t.Fatal(e)
		}
		port = socket.LocalAddr().(*net.UDPAddr).Port
		socket.Close()
		inbound := peer["inbounds"].([]any)[0].(map[string]any)
		inbound["port"] = port
		inbound["protocol"] = "hysteria"
		inbound["settings"] = map[string]any{"version": 2, "users": []any{map[string]string{"auth": nonce}}}
		stream := inbound["streamSettings"].(map[string]any)
		stream["network"] = "hysteria"
		stream["hysteriaSettings"] = map[string]int{"version": 2}
		stream["tlsSettings"].(map[string]any)["alpn"] = []string{"h3"}
	}
	raw, err := json.Marshal(peer)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "peer.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	server := exec.Command(core, "run", "-config", path)
	events, err := server.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	peerUDP := make(chan struct{}, 1)
	go func() {
		scanner := bufio.NewScanner(events)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.Contains(line, "blocked target") {
				t.Log(strings.ReplaceAll(line, nonce, "[test credential]"))
			}
			if strings.Contains(line, "tunnelling request to udp:192.0.2.17:18443") {
				select {
				case peerUDP <- struct{}{}:
				default:
				}
			}
		}
	}()
	if err = server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { server.Process.Kill(); server.Wait() }()
	peerDigest := sha256.Sum256(der)
	link := fmt.Sprintf("trojan://%s@%s:%d?security=tls&pcs=%x", nonce, endpoint, port, peerDigest)
	if engine == "mihomo" {
		link = fmt.Sprintf("hysteria2://%s@%s:%d", nonce, endpoint, port)
	}
	node, err := desktopNode(link)
	if err != nil {
		t.Fatal(err)
	}
	var physicalDNS guardDNSFlows
	scenario := engine
	if routeLoss {
		scenario = "route-loss"
	}
	var dnsServer string
	if retryScenario == "" {
		dnsServer = guardResolver(t, endpoint)
		physicalDNS = openGuardDNS(t, dnsServer, endpoint, scenario+"-before")
	}
	var retryDNS net.Conn
	var openRetryDNS func(string) net.Conn
	dnsMode := os.Getenv("NEXUS_GUARD_RETRY_DNS")
	dnsFamily, dnsMarker := "IPv4", "retry"
	if retryScenario == "disconnect-in-flight" && (dnsMode == "1" || dnsMode == "6") {
		var dial net.Dialer
		network, resolver := "udp4", "198.19.64.2:53"
		if dnsMode == "6" {
			index, err := strconv.Atoi(os.Getenv("NEXUS_GUARD_RETRY_DNS6_IFINDEX"))
			if err != nil || index <= 0 {
				t.Fatal("missing isolated IPv6 interface index")
			}
			dial = retryIPv6DNSDialer(t, index)
			network, resolver = "udp6", "[fd23:4e58:53::2]:53"
			dnsFamily, dnsMarker = "IPv6", "retry6"
		} else {
			dial = physicalDNSDialer(t, net.IPv4(198, 19, 64, 1), false)
		}
		openRetryDNS = func(phase string) net.Conn {
			c, err := dial.Dial(network, resolver)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { c.Close() })
			if err := exchangeGuardDNS(c, false, dnsMarker+"-"+phase); err != nil {
				t.Fatalf("%s UDP DNS %s control: %v", dnsFamily, phase, err)
			}
			t.Logf("%s UDP DNS %s control: matching synthetic reply", dnsFamily, phase)
			return c
		}
		retryDNS = openRetryDNS("before")
	}
	recoveryRoot = t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	var retryProbe atomic.Bool
	var unexpectedPolicy atomic.Bool
	probeReady := make(chan struct{}, 1)
	probeCancelled := make(chan error, 1)
	probe := func(ctx context.Context, s *tunSession) (int, error) {
		if retryScenario != "" && s.reconnect == nil {
			retryProbe.Store(true)
			count, err := registeredGuardFilters()
			if err != nil || count != 5 {
				unexpectedPolicy.Store(true)
			}
		}
		delay, err := probeTunURL(ctx, s, "https://"+target.String()+"/health")
		if (retryScenario == "disconnect-in-flight" || retryScenario == "pipe-status-disconnect") && s.reconnect == nil && err == nil {
			if retryDNS != nil {
				// This callback runs before the replacement can bind permits.
				err := exchangeGuardDNS(retryDNS, false, dnsMarker+"-during")
				var socketErr *net.OpError
				if !errors.As(err, &socketErr) {
					t.Errorf("%s UDP DNS during retry: expected socket denial or timeout, got %v", dnsFamily, err)
				} else {
					t.Logf("%s UDP DNS during retry, socket result: %v", dnsFamily, err)
				}
				if ctx.Err() != nil || checkReconnectBase() != nil {
					unexpectedPolicy.Store(true)
				}
			}
			probeReady <- struct{}{}
			<-ctx.Done()
			if retryScenario == "pipe-status-disconnect" && checkReconnectBase() != nil {
				unexpectedPolicy.Store(true)
			}
			probeCancelled <- ctx.Err()
			// Deliver the successful probe even after cancellation to verify
			// that a late success cannot authorize the replacement.
		}
		return delay, err
	}
	owner := "owner"
	if retryScenario == "pipe-status-disconnect" {
		user, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			t.Fatal(err)
		}
		owner = user.User.Sid.String()
	}
	tunMu.Lock()
	err = launchTunLocked(ctx, catalogOwnerRoot(recoveryRoot, owner), owner, "test", "test", node, false, true, engine, probe, nil, retryScenario != "")
	s := currentTun
	tunMu.Unlock()
	defer func() {
		tunMu.Lock()
		defer tunMu.Unlock()
		cancelTunReconnectLocked(owner)
		if currentTun != nil {
			_ = stopTunLocked(currentTun, owner)
		}
		recoverTunFor(recoveryRoot, owner)
		if recoveryPending {
			t.Error(recoveryNotice)
		}
	}()
	if err != nil {
		t.Fatal(err)
	}
	if retryScenario != "" {
		if retryScenario == "unavailable" {
			denyHealth.Store(true)
		}
		if retryScenario == "disconnect-in-flight" {
			checkDisconnectDuringReplacement(t, s, probeReady, probeCancelled)
			if openRetryDNS != nil {
				openRetryDNS("after").Close()
			}
		} else if retryScenario == "pipe-status-disconnect" {
			checkPipeDisconnectDuringReplacement(t, s, probeReady, probeCancelled)
		} else if retryScenario == "disconnect-at-start" {
			checkDisconnectAtReplacementStart(t, s)
		} else {
			checkGuardedReconnect(t, s, retryScenario, filepath.Join(filepath.Dir(core), "NexusWfpGuard.exe"))
		}
		if unexpectedPolicy.Load() {
			t.Fatal("base policy was not the sole WFP policy during the replacement HTTPS probe")
		}
		if retryProbe.Load() != (retryScenario != "disconnect" && retryScenario != "disconnect-at-start") {
			t.Fatal("unexpected replacement probe state")
		}
		if retryScenario == "unavailable" && rejectedHealth.Load() == 0 {
			t.Fatal("replacement never reached the controlled health origin")
		}
		return
	}
	physicalDNS.requireBlocked(t, scenario+"-active")
	checkNewPhysicalDNSBlocked(t, scenario+"-active", dnsServer, endpoint)
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 5 * time.Second}
	for _, ip := range []net.IP{target, target6} {
		response, err := client.Get("https://" + net.JoinHostPort(ip.String(), "443") + "/data")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 200 || response.Header.Get("X-Nexus-Test") != nonce {
			t.Fatal("HTTPS origin mismatch")
		}
		udp, err := net.DialTimeout("udp", net.JoinHostPort(ip.String(), "18443"), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer udp.Close()
		var result [64]byte
		for attempt := 0; attempt < 3; attempt++ {
			udp.SetDeadline(time.Now().Add(3 * time.Second))
			if _, err = udp.Write(challenge); err != nil {
				t.Fatal(err)
			}
			n, readErr := udp.Read(result[:])
			if readErr == nil {
				if hex.EncodeToString(result[:n]) != nonce {
					t.Fatal("UDP payload mismatch")
				}
				break
			}
			if attempt == 2 {
				t.Fatalf("UDP round trip failed: peer observed UDP=%v, origin receipts=%d, replies=%d: %v", len(peerUDP) > 0, received.Load(), echoes.Load(), readErr)
			}
		}
	}
	if routeLoss {
		// Override only the IPv4 monitor probe on the disposable VM. Keep
		// the route until the monitor has revoked the permits and stopped Xray.
		create := fmt.Sprintf(`$ErrorActionPreference='Stop'
        $nic=Get-NetIPAddress -IPAddress '%s' -AddressFamily IPv4
        $gw=(Get-NetRoute -InterfaceIndex $nic.InterfaceIndex -DestinationPrefix '0.0.0.0/0' | Sort-Object RouteMetric | Select-Object -First 1).NextHop
        if (!$gw -or (Get-NetRoute -DestinationPrefix '1.1.1.1/32' -ErrorAction SilentlyContinue)) { throw 'conflicting test route' }
        $r=New-NetRoute -DestinationPrefix '1.1.1.1/32' -InterfaceIndex $nic.InterfaceIndex -NextHop $gw -PolicyStore ActiveStore
        [Console]::Write($r.NextHop)`, endpoint)
		raw, e := routePowerShell(create)
		if e != nil {
			t.Fatalf("cannot install control route: %v", e)
		}
		gw := net.ParseIP(strings.TrimSpace(string(raw)))
		if gw == nil {
			t.Fatal("missing test gateway")
		}
		defer func() {
			script := fmt.Sprintf(`$ErrorActionPreference='Stop'; $nic=Get-NetIPAddress -IPAddress '%s' -AddressFamily IPv4; Remove-NetRoute -DestinationPrefix '1.1.1.1/32' -InterfaceIndex $nic.InterfaceIndex -NextHop '%s' -PolicyStore ActiveStore -Confirm:$false`, endpoint, gw)
			if _, e := routePowerShell(script); e != nil {
				t.Error("test route cleanup failed", e)
			}
		}()
	} else if err = s.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.done:
	case <-time.After(30 * time.Second):
		t.Fatal("core did not exit")
	}
	deadline := time.Now().Add(12 * time.Second)
	guard := filepath.Join(filepath.Dir(core), "NexusWfpGuard.exe")
	for {
		out, e := exec.Command(guard, "status").Output()
		if e != nil {
			t.Fatal(e)
		}
		if strings.TrimSpace(string(out)) == "5" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("interface permits survived engine exit")
		}
		time.Sleep(150 * time.Millisecond)
	}
	physicalDNS.requireBlocked(t, scenario+"-stopped")
	checkNewPhysicalDNSBlocked(t, scenario+"-stopped", dnsServer, endpoint)
	// Confirm network recovery through the owner path before opening fresh sockets.
	tunMu.Lock()
	recoverTunFor(recoveryRoot, "owner")
	pending := recoveryPending
	tunMu.Unlock()
	if pending {
		t.Fatal("owner recovery incomplete")
	}
	openGuardDNS(t, dnsServer, endpoint, scenario+"-after")
	t.Logf("%s: pre-existing physical TCP/UDP DNS sockets denied while protected and after crash; fresh DNS queries succeeded after owner release", engine)
	t.Logf("%s: protected system IPv4 and IPv6 HTTPS and UDP round trips; stale interface permits revoked after core exit", engine)
}
