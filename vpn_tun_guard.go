package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The preview accepts only endpoints that can be used without DNS bootstrap.
// Keep the original node intact for TLS identity and engine validation.
func guardEndpoint(node map[string]any, engine string) ([]string, error) {
	ip := net.ParseIP(nodeString(node, "server"))
	port, ok := node["port"].(int)
	if ip == nil || ip.IsLoopback() || !ip.IsGlobalUnicast() || !ok || port < 1 || port > 65535 {
		return nil, errors.New("Защищённый режим требует числовой IP и порт VPN-сервера")
	}
	protocol := "tcp"
	if engine != "xray" {
		if engine != "mihomo" || nodeString(node, "type") != "hysteria2" {
			return nil, errors.New("Транспорт пока не поддерживается защищённым режимом")
		}
		protocol = "udp"
	}
	return []string{ip.String(), strconv.Itoa(port), protocol}, nil
}

func tunGuardOutput(args ...string) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "NexusWfpGuard.exe"), args...).Output()
	if err != nil {
		return nil, errors.New("Не удалось применить операцию WFP NEXUS")
	}
	return out, nil
}
func runTunGuard(args ...string) error {
	_, err := tunGuardOutput(args...)
	return err
}
func registeredGuardFilters() (int, error) {
	raw, err := tunGuardOutput("status")
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || n < 0 || n > 8 {
		return 0, errors.New("Не удалось прочитать состояние фильтров WFP")
	}
	return n, nil
}
