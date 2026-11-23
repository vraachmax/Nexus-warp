package main

import (
	"encoding/json"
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
		if err = json.Unmarshal(gatewayConfig(node), &cfg); err != nil {
			t.Fatal(err)
		}
		if cfg.Bind != "192.168.231.1" || len(cfg.Rules) != 1 || cfg.Rules[0] != "MATCH,Nexus tunnel" || len(cfg.Proxies) != 1 || cfg.Proxies[0]["skip-cert-verify"] != false {
			t.Fatal("unexpected route")
		}
	}
	for _, link := range []string{"direct://invalid", "vless://x@example.org:443?security=none", "trojan://x@example.org:0", "vless://x@example.org:443?security=tls&type=grpc"} {
		if _, err := desktopNode(link); err == nil {
			t.Fatal(link)
		}
	}
}
