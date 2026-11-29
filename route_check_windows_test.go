package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestPackagedWindowsAdapter(t *testing.T) {
	core := os.Getenv("NEXUS_TEST_CORE")
	if core == "" {
		t.Skip("needs packaged core and elevated Windows runner")
	}
	lease, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := lease.Addr().String()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	node := map[string]any{"type": "socks5", "name": "Nexus tunnel", "server": "127.0.0.1", "port": 1}
	if err = os.WriteFile(cfg, coreConfig(node, lease.Addr().(*net.TCPAddr).Port, true), 0600); err != nil {
		t.Fatal(err)
	}
	lease.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, core, "-d", dir, "-f", cfg)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	if err = verifyWindowsRoute(ctx); err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
