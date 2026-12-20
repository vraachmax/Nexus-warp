//go:build windows && nexus_private_probe

package main

import (
 "bytes"
 "context"
 "crypto/rand"
 "crypto/sha256"
 "crypto/tls"
 "crypto/x509"
 "encoding/base64"
 "encoding/hex"
 "errors"
 "fmt"
 "io"
 "net"
 "net/http"
 "net/http/httptest"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "sync/atomic"
 "testing"
 "time"

 "golang.org/x/sys/windows"
 "golang.org/x/sys/windows/svc/mgr"
)

func TestInstalledPrivateVLESSRoundTrip(t *testing.T) {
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
	link := fmt.Sprintf("vless://%s@127.0.0.1:%d?security=tLs&pcs=%x#private-fixture", id, port, sha256.Sum256(peerCert.Raw))
	assertPrivateVLESSConfiguration(t, link)

	installer, stage := os.Getenv("NEXUS_UI_TEST_INSTALLER"), os.Getenv("NEXUS_UI_TEST_STAGE")
	if installer == "" || stage == "" {
		t.Fatal("missing verified installer or fixture stage")
	}
	controller := filepath.Join(root, "fixture-controller.exe")
	// The installed service remains a real SCM service with the ordinary pipe;
	// only the CI controller's probe, trust, and routing targets are scoped.
	ldflags := fmt.Sprintf("-X main.xrayCoreHash=%s -X main.xrayWintunHash=%s -X main.installedFixtureDER=%s -X main.installedFixtureHealthPath=%s",
		xrayCoreHash, xrayWintunHash, base64.StdEncoding.EncodeToString(originCert.Raw), privateVLESSHealthPath)
	buildCtx, stopBuild := context.WithTimeout(context.Background(), 90*time.Second)
	defer stopBuild()
	build := exec.CommandContext(buildCtx, "go", "build", "-tags", "nexus_installed_private_fixture", "-overlay", filepath.Join(stage, "installed-overlay.json"), "-ldflags", ldflags, "-o", controller, ".")
	build.Stdout, build.Stderr = os.Stdout, os.Stderr
	if err := build.Run(); err != nil { t.Fatalf("fixture controller build: %v", err) }
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	winDir := os.Getenv("SystemRoot")
	if winDir == "" { t.Fatal("cannot find the Windows PowerShell runtime") }
	powershell := filepath.Join(winDir, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	ui := exec.CommandContext(ctx, powershell, "-NoProfile", "-NonInteractive",
		"-File", "scripts/tests/installed-private-vless.ps1", "-Installer", installer, "-FixtureController", controller)
	// GitHub's pwsh host exports a PowerShell 7 module path, which the
	// required Windows PowerShell 5.1 UIAutomation process must not inherit.
	for _, env := range os.Environ() {
		if !strings.HasPrefix(strings.ToLower(env), "psmodulepath=") {
			ui.Env = append(ui.Env, env)
		}
	}
	ui.Env = append(ui.Env, "NEXUS_UI_FIXTURE_LINK="+link, "NEXUS_UI_FIXTURE_STATE="+root)
	ui.Stdout, ui.Stderr = os.Stdout, os.Stderr
	if err := ui.Start(); err != nil { t.Fatal("could not launch installed UI fixture:", err) }
	result := make(chan error, 1)
	exit := false
	go func() { result <- ui.Wait() }()
	defer func() {
		if !exit {
			cancel()
			<-result
		}
	}()
	wait := func(name string) {
		t.Helper()
		timer := time.NewTimer(65*time.Second)
		defer timer.Stop()
		tick := time.NewTicker(120*time.Millisecond)
		defer tick.Stop()
		for {
			if _, err := os.Stat(filepath.Join(root, name)); err == nil { return }
			select {
			case err := <-result:
				exit = true
				t.Fatalf("installed UI exited before %s: %v", name, err)
			case <-timer.C:
				t.Fatalf("installed UI did not reach %s", name)
			case <-tick.C:
			}
		}
	}
	signal := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), nil, 0600); err != nil {
			t.Fatalf("could not signal %s", name)
		}
	}
	wait("imported")
	if observed, count := privateVLESSRouteSnapshot(t); observed != defaults || count != 0 || tunAdapterUp() || healthHits.Load() != 0 || echoHits.Load() != 0 {
		t.Fatal("installed import did not remain idle until explicit connect")
	}
	t.Log("PASS: installed UI imported mixed-case pinned TLS VLESS and stayed idle")
	signal("allow-connect")
	wait("connected")
	if healthHits.Load() < 1 { t.Fatal("isolated HTTPS origin did not observe readiness") }

	if observed, count := privateVLESSRouteSnapshot(t); observed != defaults || count != 2 {
		t.Fatal("expected only the two fixture routes with unchanged default and split routes")
	}
	routesSeen, err := sampleTunRoutes()
	if err != nil || !routesSeen.IPv4 || !routesSeen.IPv6 {
		t.Fatal("both fixture routes must point to the TUN before client traffic")
	}
	t.Log("PASS: installed UI connected with real private HTTPS readiness and only fixture routes")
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

	signal("allow-disconnect")
	wait("disconnected")
	if tunAdapterUp() { t.Fatal("normal UI disconnect left the TUN active") }
	if observed, count := privateVLESSRouteSnapshot(t); observed != defaults || count != 0 {
		t.Fatal("fixture routes remained or baseline default routes changed")
	}
	if observed, err := physicalDNSDigest(); err != nil || observed != dns { t.Fatal("physical DNS was not restored") }
	systemRoot := os.Getenv("SystemRoot")
	journal := journalPath(filepath.Join(systemRoot, "System32", "config", "systemprofile", "AppData", "Roaming", "nexus-native-service"))
	if systemRoot == "" { t.Fatal("cannot resolve installed service recovery state") }
	if _, err := os.Stat(journal); !os.IsNotExist(err) { t.Fatal("installed service recovery journal survived disconnect") }
	t.Log("PASS: clicking installed UI disconnect restored baseline routes and DNS before uninstall")
	signal("allow-uninstall")
	select {
	case err := <-result:
		exit = true
		if err != nil { t.Fatal("installed fixture lifecycle:", err) }
	case <-time.After(35*time.Second):
		t.Fatal("installed fixture did not finish cleanly")
	}
}
