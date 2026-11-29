package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"nexus-connect/internal/vpnhub"
)

//go:embed scripts/windows-network/NEXUS-Privacy-Check.ps1
var privacyCheck []byte

func launchPrivacyCheck(w http.ResponseWriter, r *http.Request, root string) {
	path := filepath.Join(root, "NexusPrivacyCheck.ps1")
	if err := os.WriteFile(path, privacyCheck, 0600); err != nil {
		fail(w, 500, err)
		return
	}
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(shell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", path)
	configureConsole(cmd)
	if err := cmd.Start(); err != nil {
		fail(w, 500, err)
		return
	}
	go cmd.Wait()
	send(w, 200, map[string]string{"message": "Открыта диагностика Windows. Следуйте подсказкам в отдельном окне."})
}
func nodeLatency(ctx context.Context, node map[string]any) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", node["server"].(string))
	unavailable := errors.New("Сервер не ответил на TCP-проверку")
	if e != nil {
		return 0, unavailable
	}
	for _, ip := range ips {
		if !vpnhub.PublicAddress(ip) {
			return 0, unavailable
		}
	}
	for _, ip := range ips {
		start := time.Now()
		c, e := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), fmt.Sprint(node["port"])))
		if e == nil {
			c.Close()
			return time.Since(start).Milliseconds(), nil
		}
	}
	return 0, unavailable
}

func verifyWindowsRoute(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", `$ErrorActionPreference='Stop'
 $adapter=Get-NetAdapter -Name NexusVPN
 $route=Find-NetRoute -RemoteIPAddress 1.1.1.1 | Where-Object { $_.PSObject.Properties['DestinationPrefix'] }
 if (!$route -or $route.InterfaceIndex -ne $adapter.ifIndex -or $adapter.Status -ne 'Up') {exit 1}`)
	if cmd.Run() != nil {
		return errors.New("Windows не подтвердила маршрут через NexusVPN. Запустите Nexus от администратора и проверьте конфликт с другим VPN.")
	}
	return nil
}
