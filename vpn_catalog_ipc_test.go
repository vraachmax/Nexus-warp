package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"nexus-connect/internal/vpnhub"
)

func largeSubscriptionCatalog(t *testing.T) savedCatalog {
	t.Helper()
	data := savedCatalog{Version: 1}
	for source := 0; source < 2; source++ {
		var lines []string
		for row := 0; row < 1000; row++ {
			host := fmt.Sprintf("fixture-%d-%d.%s.%s.invalid", source, row, strings.Repeat("a", 50), strings.Repeat("b", 50))
			lines = append(lines, "vless://00000000-0000-4000-8000-000000000001@"+host+":443?security=tls#"+strings.Repeat("🌐", 100))
		}
		parsed, unsupported, err := vpnhub.CatalogBodyLinks(strings.Join(lines, "\n"))
		if err != nil || len(parsed) != len(lines) || unsupported != 0 {
			t.Fatal("synthetic HTTPS response body did not parse")
		}
		_, rows, rejected := catalogNodes(parsed, true)
		if len(rows) != len(lines) || rejected.total() != 0 {
			t.Fatal("synthetic supported servers did not all parse")
		}
		if err := data.upsert(fmt.Sprintf("https://source-%d.invalid/list", source), false, rows, rejected.total()); err != nil {
			t.Fatal(err)
		}
	}
	return data
}

func TestLargeCatalogIPCReply(t *testing.T) {
	data := largeSubscriptionCatalog(t)
	raw, err := json.Marshal(data.public())
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) <= 1<<20 {
		t.Fatalf("fixture no longer crosses the old IPC limit: %d bytes", len(raw))
	}
	const path = "api/vpn-catalog"
	response := controllerReadResponse(path, 200, bytes.NewReader(raw))
	if response.Status != 200 || !bytes.Equal(response.Body, raw) {
		t.Fatalf("valid large catalog rejected: HTTP %d for %d bytes", response.Status, len(raw))
	}
	if over := controllerReadResponse("api/status", 200, bytes.NewReader(raw)); over.Status != 500 {
		t.Fatal("unrelated response limit changed")
	}
	t.Logf("catalog IPC: %d compatible rows, %d bytes; unrelated response cap enforced", maxCatalogRows, len(raw))
}
