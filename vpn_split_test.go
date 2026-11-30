package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The Windows live TUN test consumes these exact configurations, replacing
// adapter routes and the VPN peer with isolated test destinations.
func TestDesktopSplitPolicy(t *testing.T) {
	node, err := desktopNode("trojan://fixture@192.0.2.1:443?security=tls")
	if err != nil {
		t.Fatal(err)
	}
	for _, engine := range []string{"xray", "mihomo"} {
		for _, split := range []bool{false, true} {
			var raw []byte
			if engine == "xray" {
				raw, err = xrayConfig(node, 0, "", split)
			} else {
				raw, err = tunConfig(node, "127.0.0.1:1", "fixture", split)
			}
			if err != nil {
				t.Fatal(err)
			}
			var cfg map[string]any
			if err = json.Unmarshal(raw, &cfg); err != nil {
				t.Fatal(err)
			}
			if !split {
				if engine == "xray" && len(cfg["outbounds"].([]any)) != 1 {
					t.Fatal("protected Xray has direct outbound")
				}
				if engine == "mihomo" && len(cfg["rules"].([]any)) != 1 {
					t.Fatal("protected Mihomo has bypass rule")
				}
				continue
			}
			if dir := os.Getenv("NEXUS_SPLIT_FIXTURE_DIR"); dir != "" {
				if err = os.WriteFile(filepath.Join(dir, engine+".json"), raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
