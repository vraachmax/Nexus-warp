package main

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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

func runTunGuard(args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "NexusWfpGuard.exe"), args...).Run() != nil {
		return errors.New("Не удалось применить операцию WFP NEXUS")
	}
	return nil
}
