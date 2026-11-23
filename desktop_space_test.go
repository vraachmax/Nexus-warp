package main

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestDesktopGatewayRoute(t *testing.T) {
	for _, link := range []string{"trojan://secret@example.org:443?sni=edge.example.org", "vless://2743e711-26b9-466c-9122-e48349eff593@example.org:443?security=reality&sni=edge.example.org&pbk=abc&sid=01", "vless://2743e711-26b9-466c-9122-e48349eff593@example.org:443?security=tls&type=ws&path=%2Fsocket&host=edge.example.org"} {
		node, err := desktopNode(link)
		if err != nil {
			t.Fatal(err)
		}
		var cfg struct {
			Bind    string `json:"bind-address"`
			Rules   []string
			Proxies []map[string]any
		}
		if err = json.Unmarshal(gatewayConfig(node, 12345), &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Bind != "127.0.0.1" || len(cfg.Rules) != 1 || cfg.Rules[0] != "MATCH,Nexus tunnel" || len(cfg.Proxies) != 1 || cfg.Proxies[0]["skip-cert-verify"] != false {
			t.Fatal("unexpected route")
		}
	}
	for _, link := range []string{"direct://invalid", "vless://x@example.org:443?security=none", "trojan://x@example.org:0", "vless://x@example.org:443?security=tls&type=grpc"} {
		if _, err := desktopNode(link); err == nil {
			t.Fatal(link)
		}
	}
}

func TestExitLockPersistsAfterMismatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ip")
	if err := verifyExit(path, "1.1.1.1"); err != nil {
		t.Fatal(err)
	}
	if err := verifyExit(path, "8.8.8.8"); err == nil {
		t.Fatal("exit changed")
	}
	if err := verifyExit(path, "1.1.1.1"); err != nil {
		t.Fatal(err)
	}
}
func TestVMessAndShadowsocksLinks(t *testing.T) {
	v := base64.RawStdEncoding.EncodeToString([]byte(`{"add":"node.example","port":"443","id":"abc","net":"ws","tls":"tls","sni":"edge.example","aid":0}`))
	for _, line := range []string{"vmess://" + v, "ss://YWVzLTEyOC1nY206cGFzcw@node.example:443"} {
		n, err := desktopNode(line)
		if err != nil || n["port"] != 443 || n["server"] != "node.example" {
			t.Fatal(err)
		}
	}
	if _, err := desktopNode("ss://YWVzLTEyOC1nY206cGFzcw@node.example:443?plugin=unsupported"); err == nil {
		t.Fatal("silently ignored plugin")
	}
}

func TestHappDesktopNodeFormats(t *testing.T) {
	for _, line := range []string{"socks://user:pass@example.org:1080", "socks://dXNlcjpwYXNz@example.org:1080", "socks://" + base64.StdEncoding.EncodeToString([]byte("user:pass@example.org:1080"))} {
		n, e := desktopNode(line)
		if e != nil || n["username"] != "user" || n["password"] != "pass" || n["port"] != 1080 {
			t.Fatal("SOCKS5 import failed")
		}
	}
	n, e := desktopNode("hy2://user:pass@example.org/?sni=tls.example.org&obfs=salamander&obfs-password=test")
	if e != nil || n["password"] != "user:pass" || n["port"] != 443 || n["obfs"] != "salamander" {
		t.Fatal("Hysteria2 import")
	}
	if _, e := desktopNode("hy2://pass@example.org?insecure=1"); e == nil {
		t.Fatal("unexpected insecure import")
	}
}
