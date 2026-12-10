//go:build windows && nexus_private_probe

package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"

	"nexus-connect/internal/service"
)

const (
	privateVLESSIPv4    = "198.18.253.17"
	privateVLESSIPv6    = "fd23:4e58:53::17"
	privateVLESSLocalIP = "198.18.253.21"
)

var (
	privateVLESSRoots      *x509.CertPool
	privateVLESSHealthPath string
)

// Both functions are reachable only in the overlaid Go test executable.
// The HTTP CONNECT probe, response requirement and TLS verification stay real.
func privateVLESSHealth(ctx context.Context, session *tunSession) (int, error) {
	return probeTunURL(ctx, session, "https://"+privateVLESSIPv4+privateVLESSHealthPath)
}

func privateVLESSProbeTLS() *tls.Config {
	return &tls.Config{RootCAs: privateVLESSRoots, MinVersion: tls.VersionTLS12}
}

func privateVLESSCertificate(t *testing.T, dir, name string, ip net.IP) (*x509.Certificate, tls.Certificate, string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: serial, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{ip}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage: x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pemKey, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := filepath.Join(dir, name+".pem"), filepath.Join(dir, name+"-key.pem")
	for path, block := range map[string]*pem.Block{
		certPath: {Type: "CERTIFICATE", Bytes: der}, keyPath: {Type: "EC PRIVATE KEY", Bytes: pemKey},
	} {
		if err := os.WriteFile(path, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return cert, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, certPath, keyPath
}

func privateVLESSRouteSnapshot(t *testing.T) (string, int) {
	t.Helper()
	raw, err := routePowerShell(`$ErrorActionPreference='Stop'
	$routes=@(Get-NetRoute -PolicyStore ActiveStore)
	$defaults=@($routes | Where-Object DestinationPrefix -in '0.0.0.0/0','::/0','0.0.0.0/1','128.0.0.0/1','::/1','8000::/1' |
	 Sort-Object DestinationPrefix,InterfaceIndex,NextHop,RouteMetric |
	 Select-Object DestinationPrefix,InterfaceIndex,NextHop,RouteMetric)
	$fixture=@($routes | Where-Object DestinationPrefix -in '198.18.253.17/32','fd23:4e58:53::17/128')
	@{ defaults=(ConvertTo-Json -Compress -InputObject $defaults); fixtureCount=$fixture.Count } | ConvertTo-Json -Compress`)
	var result struct {
		Defaults     string
		FixtureCount int
	}
	if err != nil || json.Unmarshal(raw, &result) != nil || result.Defaults == "" {
		t.Fatal("could not read Windows route evidence")
	}
	return result.Defaults, result.FixtureCount
}

func startPrivateVLESSPeer(t *testing.T, core, dir, id, certFile, keyFile string, origin *net.TCPAddr) (uint16, string) {
	t.Helper()
	reserve, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(reserve.Addr().(*net.TCPAddr).Port)
	reserve.Close()
	access := filepath.Join(dir, "peer-access.log")
	config := map[string]any{
		"log": map[string]string{"access": access, "loglevel": "warning"},
		"inbounds": []any{map[string]any{
			"listen": "127.0.0.1", "port": port, "protocol": "vless", "tag": "fixture-vless",
			"settings": map[string]any{"decryption": "none", "clients": []any{map[string]string{"id": id, "email": "fixture-vless"}}},
			"streamSettings": map[string]any{"security": "tls", "tlsSettings": map[string]any{
				"certificates": []any{map[string]string{"certificateFile": certFile, "keyFile": keyFile}},
			}},
		}},
		"outbounds": []any{
			map[string]string{"tag": "discard", "protocol": "blackhole"},
			map[string]any{"tag": "fixture-origin", "protocol": "freedom", "sendThrough": "127.0.0.1", "settings": map[string]any{
				"redirect": origin.String(), "finalRules": []any{
					map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}, "port": origin.Port},
				},
			}},
		},
		"routing": map[string]any{"rules": []any{map[string]any{
			"type": "field", "inboundTag": []string{"fixture-vless"}, "network": "tcp",
			"ip": []string{privateVLESSIPv4 + "/32"}, "port": 443, "outboundTag": "fixture-origin",
		}}},
	}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "peer.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	peer := exec.Command(core, "run", "-config", path)
	peer.Dir = dir
	if err := peer.Start(); err != nil {
		t.Fatal("could not start bundled Xray VLESS peer")
	}
	release, err := bindGateway(peer.Process.Pid)
	if err != nil {
		_ = peer.Process.Kill()
		_ = peer.Wait()
		t.Fatal("cannot scope the test peer to its owning process")
	}
	done := make(chan error, 1)
	go func() { done <- peer.Wait() }()
	t.Cleanup(func() {
		release()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("fixture peer failed to exit")
		}
	})
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", port), 200*time.Millisecond)
		if err == nil {
			conn.Close()
			return port, access
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("loopback Xray peer did not become ready")
	return 0, ""
}

func assertPrivateVLESSConfiguration(t *testing.T, link string) {
	t.Helper()
	node, err := desktopNode(link)
	if err != nil || selectTunEngine(node) != "xray" {
		t.Fatal("controlled profile cannot be resolved as Xray")
	}
	raw, err := xrayTunConfig(node)
	if err != nil {
		t.Fatal("controlled profile cannot generate a configuration")
	}
	var config struct {
		Inbounds []struct {
			Settings struct {
				Routes     []string `json:"autoSystemRoutingTable"`
				LeakPolicy []string `json:"autoSystemWfpBlockLeak"`
				DNS        []string `json:"dns"`
			}
		}
	}
	if json.Unmarshal(raw, &config) != nil || len(config.Inbounds) != 1 {
		t.Fatal("unexpected client config structure")
	}
	settings := config.Inbounds[0].Settings
	if !slices.Equal(settings.Routes, []string{privateVLESSIPv4 + "/32", privateVLESSIPv6 + "/128"}) ||
		!slices.Equal(settings.DNS, []string{privateVLESSIPv4, privateVLESSIPv6}) ||
		!slices.Equal(settings.LeakPolicy, []string{"dns", "misconfigtun"}) {
		t.Fatal("refusing to start: fixture-only routes, DNS scope or unchanged leak policy not confirmed")
	}
}

func TestPrivateVLESSControllerRoundTrip(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("requires a disposable GitHub-hosted Windows runner")
	}
	manager, err := mgr.Connect()
	if err != nil {
		t.Fatal("cannot confirm the disposable controller service scope")
	}
	installed, serviceErr := manager.OpenService(controllerName)
	if serviceErr == nil {
		installed.Close()
	}
	manager.Disconnect()
	interfaces, err := net.Interfaces()
	if err != nil || !errors.Is(serviceErr, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		t.Fatal("refusing to run beside an existing NEXUS service or unknown interface state")
	}
	for _, adapter := range interfaces {
		if strings.EqualFold(adapter.Name, tunDevice) {
			t.Fatal("refusing to reuse a pre-existing NEXUS adapter")
		}
	}
	defaults, routes := privateVLESSRouteSnapshot(t)
	dns, err := physicalDNSDigest()
	if err != nil || routes != 0 {
		t.Fatal("cannot establish clean fixture routes and physical DNS")
	}
	t.Cleanup(func() {
		if observed, count := privateVLESSRouteSnapshot(t); observed != defaults || count != 0 || tunAdapterUp() {
			t.Error("final route/adapter state differs from the disposable fixture baseline")
		}
	})
	root, peerDir := t.TempDir(), t.TempDir()
	core, err := verifiedXrayCore()
	if err != nil {
		t.Fatal(err)
	}
	originCert, pair, _, _ := privateVLESSCertificate(t, peerDir, "origin", net.ParseIP(privateVLESSIPv4))
	peerCert, _, certPath, keyPath := privateVLESSCertificate(t, peerDir, "peer", net.IPv4(127, 0, 0, 1))
	privateVLESSRoots = x509.NewCertPool()
	privateVLESSRoots.AddCert(originCert)
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("%x-%x-%x-%x-%x", nonce[:4], nonce[4:6], nonce[6:8], nonce[8:10], nonce[10:16])
	marker := hex.EncodeToString(nonce[16:])
	privateVLESSHealthPath = "/health/" + marker
	echoPath := "/echo/" + marker
	var healthHits, echoHits atomic.Int32
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.Method != http.MethodGet || r.Host != privateVLESSIPv4 {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case privateVLESSHealthPath:
			healthHits.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case echoPath:
			echoHits.Add(1)
			_, _ = io.WriteString(w, marker)
		default:
			http.NotFound(w, r)
		}
	}))
	origin.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	origin.StartTLS()
	defer origin.Close()
	port, access := startPrivateVLESSPeer(t, core, peerDir, id, certPath, keyPath, origin.Listener.Addr().(*net.TCPAddr))
	link := fmt.Sprintf("vless://%s@127.0.0.1:%d?security=tls&pcs=%x#private-fixture", id, port, sha256.Sum256(peerCert.Raw))
	assertPrivateVLESSConfiguration(t, link)

	oldMode, oldRoot := controllerServiceMode, recoveryRoot
	controllerServiceMode, recoveryRoot = true, root
	defer func() { controllerServiceMode, recoveryRoot = oldMode, oldRoot }()
	defer func() {
		tunMu.Lock()
		defer tunMu.Unlock()
		if currentTun != nil {
			if err := stopTunLocked(currentTun, currentTun.owner); err != nil {
				t.Error("test-owned TUN cleanup failed")
			}
		}
	}()
	path := fmt.Sprintf("%s.private.%d", pipeName, os.Getpid())
	handle, err := newControllerPipe(path, true)
	if err != nil {
		t.Fatal(err)
	}
	server := os.NewFile(uintptr(handle), path)
	defer server.Close()
	a := &api{service: &service.Service{Root: root}}
	pipeDone := make(chan error, 1)
	go func() {
		logger := log.New(io.Discard, "", 0)
		for range 4 {
			if err := serveControllerPipeRequest(a, handle, server, logger); err != nil {
				pipeDone <- err
				return
			}
		}
		pipeDone <- nil
	}()
	request := func(route string, data map[string]any, stage string) controllerResponse {
		t.Helper()
		raw, _ := json.Marshal(data)
		response, err := roundTripControllerTestPipe(path, controllerRequest{Path: route, Method: "POST", Body: raw})
		if err != nil || response.Status != 200 {
			var rejected struct{ Error string }
			_ = json.Unmarshal(response.Body, &rejected)
			reason := "unclassified controller error"
			switch rejected.Error {
			case "Xray: HTTPS через выбранный узел недоступен":
				reason = "private HTTPS probe did not complete"
			case "Xray: проверка HTTPS не подтверждена":
				reason = "private HTTPS probe response was rejected"
			case "Маршруты IPv4 и IPv6 через NEXUS не подтверждены":
				reason = "fixture route sampling failed"
			case "Не удалось подтвердить адаптер NEXUS":
				reason = "TUN adapter was not confirmed"
			case "Движок завершился при запуске TUN":
				reason = "packaged Xray exited during TUN startup"
			case "Выбранный движок отклонил конфигурацию TUN":
				reason = "packaged Xray rejected client configuration"
			}
			t.Fatalf("%s: controller status=%d; %s; private HTTPS receipts=%d; IPC error=%v",
				stage, response.Status, reason, healthHits.Load(), err)
		}
		return response
	}
	catalog := request("api/vpn-catalog", map[string]any{"action": "import", "link": link, "consent": true}, "VLESS import")
	var imported struct{ Nodes []map[string]string }
	if json.Unmarshal(catalog.Body, &imported) != nil || len(imported.Nodes) != 1 || imported.Nodes[0]["engine"] != "xray" {
		t.Fatal("controller did not save exactly one authenticated TLS VLESS profile")
	}
	row := imported.Nodes[0]
	idle := request("api/vpn-tun", map[string]any{"action": "state"}, "idle after import")
	if !pipeTunStateMatches(idle, false) || tunAdapterUp() || healthHits.Load() != 0 || echoHits.Load() != 0 {
		t.Fatal("import started traffic or an adapter")
	}
	t.Log("PASS: real authorized Named Pipe imported pinned TLS VLESS; no automatic connection")
	connected := request("api/vpn-tun", map[string]any{
		"action": "connect", "consent": true, "sourceID": row["sourceID"], "nodeID": row["id"],
	}, "explicit connect")
	var state map[string]any
	if json.Unmarshal(connected.Body, &state) != nil || state["active"] != true ||
		state["engine"] != "xray" || state["nodeID"] != row["id"] || healthHits.Load() < 1 {
		t.Fatal("controller did not confirm the real private HTTPS 204 exchange")
	}
	if observed, count := privateVLESSRouteSnapshot(t); observed != defaults || count != 2 {
		t.Fatal("expected only the two fixture routes with unchanged default and split routes")
	}
	routesSeen, err := sampleTunRoutes()
	if err != nil || !routesSeen.IPv4 || !routesSeen.IPv6 {
		t.Fatal("both fixture routes must point to the TUN before client traffic")
	}
	t.Log("PASS: explicit controller connect completed over the verified private HTTPS 204; fixture routes installed")
	dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(privateVLESSLocalIP)}, Timeout: 5 * time.Second}
	transport := &http.Transport{
		Proxy: nil, DisableKeepAlives: true, TLSClientConfig: privateVLESSProbeTLS(),
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != privateVLESSIPv4+":443" {
				return nil, errors.New("non-fixture dial refused")
			}
			return dialer.DialContext(ctx, "tcp4", address)
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	reply, err := client.Get("https://" + privateVLESSIPv4 + echoPath)
	if err != nil {
		t.Fatal("fixture HTTPS request through the TUN failed:", err)
	}
	body, err := io.ReadAll(io.LimitReader(reply.Body, 256))
	reply.Body.Close()
	if err != nil || reply.StatusCode != 200 || !bytes.Equal(body, []byte(marker)) || echoHits.Load() != 1 {
		t.Fatal("challenge was not observed on both client and private HTTPS origin")
	}
	peerAcceptances := 0
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		accessRaw, _ := os.ReadFile(access)
		peerAcceptances = 0
		for _, line := range strings.Split(string(accessRaw), "\n") {
			if strings.Contains(line, "accepted tcp:"+privateVLESSIPv4+":443") &&
				strings.Contains(line, "email: fixture-vless") &&
				strings.Contains(line, "[fixture-vless ") && strings.Contains(line, " fixture-origin]") {
				peerAcceptances++
			}
		}
		if peerAcceptances >= 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if peerAcceptances < 2 {
		t.Fatal("Xray peer did not attest both authenticated fixture-only stream destinations")
	}
	t.Log("PASS: socket bound to the real TUN exchanged one unique HTTPS challenge; authenticated VLESS peer and origin independently observed it")

	disconnected := request("api/vpn-tun", map[string]any{"action": "disconnect", "consent": true}, "owner disconnect")
	var restored map[string]any
	if json.Unmarshal(disconnected.Body, &restored) != nil || !pipeTunStateMatches(disconnected, false) ||
		restored["adapter"] != false || tunAdapterUp() {
		t.Fatal("controller did not clear the owned TUN")
	}
	if observed, count := privateVLESSRouteSnapshot(t); observed != defaults || count != 0 {
		t.Fatal("fixture routes remained or baseline default routes changed")
	}
	if observed, err := physicalDNSDigest(); err != nil || observed != dns {
		t.Fatal("physical DNS baseline did not survive")
	}
	if _, err := os.Stat(journalPath(root)); !os.IsNotExist(err) {
		t.Fatal("owned journal survived disconnect")
	}
	if err := <-pipeDone; err != nil {
		t.Fatal(err)
	}
	t.Log("PASS: authenticated owner disconnect removed TUN, fixture routes and journal; default routes and physical DNS matched baseline")
}
