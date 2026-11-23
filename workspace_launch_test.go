package main

import (
	"strings"
	"testing"
)

func TestSandboxModes(t *testing.T) {
	for _, tool := range []string{"chatgpt", "claude", "codex"} {
		config, err := sandboxConfig(tool, true, "1.1.1.1:443")
		if err != nil || !strings.Contains(config, "-EncodedCommand") || !strings.Contains(config, "<Networking>Enable") || strings.Contains(config, "MappedFolder") {
			t.Fatal(tool)
		}
		if _, err := sandboxConfig(tool, false, ""); err == nil {
			t.Fatal("missing consent")
		}
	}
	if _, err := sandboxConfig("arbitrary", true, ""); err == nil {
		t.Fatal("unknown target")
	}
	config, err := sandboxConfig("shield", false, "")
	if err != nil || !strings.Contains(config, "<Networking>Disable") || strings.Contains(config, "LogonCommand") {
		t.Fatal("offline sandbox")
	}
}

func TestRejectMissingGateway(t *testing.T) {
	for _, g := range []string{"", "127.0.0.1:443", "192.168.1.1:443", "example.org:443"} {
		if _, err := sandboxConfig("chatgpt", true, g); err == nil {
			t.Fatal(g)
		}
	}
}
