package main

import (
	"encoding/json"
	"net/http"
	"runtime"
	"testing"

	"nexus-connect/internal/service"
)

func TestGuestAppsReadinessUsesExistingStateIPC(t *testing.T) {
	store, err := service.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	response := controllerDispatch(&api{service: store}, controllerRequest{
		Path: "api/desktop-space", Method: http.MethodPost,
		Body: json.RawMessage(`{"action":"state","guestApps":true}`),
	})
	if runtime.GOOS != "windows" {
		if response.Status != http.StatusBadRequest {
			t.Fatalf("read-only state request did not reach Windows platform gate: %d", response.Status)
		}
		return
	}
	var body struct{ Guest string }
	if response.Status != http.StatusOK || json.Unmarshal(response.Body, &body) != nil {
		t.Fatalf("invalid guest readiness response: %d", response.Status)
	}
	switch body.Guest {
	case "stopped", "unavailable", "viewer-missing":
	default:
		t.Fatal("fresh workspace storage cannot have a prepared guest")
	}
}
