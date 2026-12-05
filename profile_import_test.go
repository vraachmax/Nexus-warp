package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nexus-connect/internal/service"
)

type importOnlyRunner struct{ t *testing.T }

func (r importOnlyRunner) Run(_ context.Context, _ string, _ ...string) (string, error) {
	r.t.Fatal("import invoked a network command")
	return "", nil
}

func TestControllerLocalProfileImport(t *testing.T) {
	root := t.TempDir()
	store, err := service.New(root, importOnlyRunner{t})
	if err != nil {
		t.Fatal(err)
	}
	controller := &api{service: store}
	const key = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	const config = "[Interface]\nPrivateKey = " + key + "\nAddress = 10.77.0.2/32\n" +
		"[Peer]\nPublicKey = " + key + "\nEndpoint = 192.0.2.1:51820\nAllowedIPs = 192.0.2.0/24\n"
	submit := func(input string, wantStatus int, wantCode string) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"name": "local-preview", "config": input})
		if err != nil {
			t.Fatal(err)
		}
		response := controllerDispatch(controller, controllerRequest{Path: "api/profiles", Method: "POST", Body: body})
		var result map[string]string
		if err := json.Unmarshal(response.Body, &result); err != nil {
			t.Fatal("profile response is not a result object")
		}
		if response.Status != wantStatus || result["code"] != wantCode {
			t.Fatalf("profile result status=%d, expected %d and code %q", response.Status, wantStatus, wantCode)
		}
		if wantStatus == 201 && result["name"] != "local-preview" {
			t.Fatal("missing imported profile name")
		}
		if strings.Contains(string(response.Body), key) || strings.Contains(string(response.Body), "synthetic.invalid") {
			t.Fatal("profile input was echoed")
		}
	}
	submit(config, 201, "")
	path := filepath.Join(root, "profiles", "local-preview.conf")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	submit(strings.Replace(config, "10.77.0.2", "10.77.0.3", 1), 400, "profile_exists")
	submit(config+"https://synthetic.invalid/private\n", 400, "profile_invalid")
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("duplicate or rejected import changed the installed profile")
	}
}
