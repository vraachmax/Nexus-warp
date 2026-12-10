//go:build windows

package main

import (
	"encoding/json"
	"testing"

	"nexus-connect/internal/service"
)

func TestLargeSavedCatalogWindowsDispatch(t *testing.T) {
	root := t.TempDir()
	const owner = "fixture-owner"
	data := largeSubscriptionCatalog(t)
	if err := newCatalogStore(catalogOwnerRoot(root, owner)).write(data); err != nil {
		t.Fatal(err)
	}
	result := controllerDispatchScoped(&api{service: &service.Service{Root: root}}, controllerRequest{
		Path: "api/vpn-catalog", Method: "POST", Body: []byte(`{"action":"list"}`),
	}, owner)
	var reply struct {
		Nodes   []map[string]string
		Sources []map[string]any
	}
	if result.Status != 200 || json.Unmarshal(result.Body, &reply) != nil ||
		len(reply.Nodes) != maxCatalogRows || len(reply.Sources) != 2 || len(result.Body) <= 1<<20 {
		t.Fatalf("Windows owner-scoped catalog reply: status=%d bytes=%d nodes=%d sources=%d",
			result.Status, len(result.Body), len(reply.Nodes), len(reply.Sources))
	}
	t.Logf("Windows DPAPI restore and controller dispatch returned %d rows (%d bytes)", len(reply.Nodes), len(result.Body))
}
