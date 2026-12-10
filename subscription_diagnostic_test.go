package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"nexus-connect/internal/vpnhub"
)

func TestSubscriptionDiagnosticFixtures(t *testing.T) {
	const lead = "vless://12345678-1234-1234-1234-123456789abc@private-fixture.invalid:443?security=tls"
	const valid = lead + "#REDACTION_SENTINEL"
	const rejected = lead + "&type=fixture-unknown#REDACTION_SENTINEL"
	const jsonWithoutNode = `{"outbounds":[{"protocol":"vless","tag":"REDACTION_SENTINEL"}]}`
	old, err := vpnhub.InspectSubscriptionBody(jsonWithoutNode)
	if err != nil || old.Protocols["vless"] != 1 {
		t.Fatal("fixture no longer demonstrates the legacy format-only count")
	}
	cases := []struct {
		name, body, format, reason     string
		importable, skipped, transport int
	}{
		{"empty", " \ufeff\n ", "unknown", "empty", 0, 0, 0},
		{"HTML", "<!DOCTYPE html><html>REDACTION_SENTINEL</html>", "html", "html", 0, 0, 0},
		{"encoded HTML", base64.StdEncoding.EncodeToString([]byte("<html>REDACTION_SENTINEL</html>")), "html", "html", 0, 0, 0},
		{"encoding", "!%REDACTION_SENTINEL", "unknown", "unrecognized-encoding", 0, 0, 0},
		{"unknown content", base64.StdEncoding.EncodeToString([]byte("REDACTION_SENTINEL")), "unknown", "unrecognized-content", 0, 0, 0},
		{"broken JSON", `{"outbounds":[REDACTION_SENTINEL`, "structured-json", "malformed-json", 0, 0, 0},
		{"recognized only", jsonWithoutNode, "structured-json", "no-valid-servers", 0, 1, 0},
		{"invalid Clash", "proxies: &shared [REDACTION_SENTINEL]", "clash-yaml", "invalid-clash", 0, 0, 0},
		{"unsupported transport", rejected, "share-links", "no-valid-servers", 0, 1, 1},
		{"valid mixed and dedup", base64.StdEncoding.EncodeToString([]byte(valid + "\n" + valid + "\n" + rejected)), "share-links", "", 1, 1, 1},
		{"body cap", strings.Repeat("x", 1<<20+1), "unknown", "body-limit", 0, 0, 0},
		{"row cap", strings.Repeat(valid+"\n", 1001), "share-links", "row-limit", 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidates, err := vpnhub.ParseCatalogBody(tc.body)
			_, rows, got := evaluateCatalog(candidates, true)
			want := catalogDiagnostic{Format: tc.format, Reason: tc.reason, Importable: tc.importable, Skipped: tc.skipped,
				catalogRejections: catalogRejections{ParseSkipped: tc.skipped - tc.transport, UnsupportedTransport: tc.transport}}
			if got != want || len(rows) != tc.importable || (err != nil && tc.reason == "") {
				t.Fatalf("diagnostic mismatch: got %+v want %+v", got, want)
			}
			if tc.reason != "" {
				w := httptest.NewRecorder()
				catalogImportError(w, &catalogContentError{got})
				assertRedactedSubscriptionReply(t, w.Body.Bytes())
				var response struct{ Diagnostic catalogDiagnostic }
				if w.Code != 400 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Diagnostic != want {
					t.Fatal("diagnostic reply did not preserve the fixed fields")
				}
			}
		})
	}
}

func assertRedactedSubscriptionReply(t *testing.T, data []byte) {
	t.Helper()
	for _, private := range []string{"REDACTION_SENTINEL", "private-fixture", "12345678", "://"} {
		if strings.Contains(string(data), private) {
			t.Fatal("diagnostic contained synthetic private data")
		}
	}
}

func TestSubscriptionPreviewControllerCatalogParity(t *testing.T) {
	const prefix = "vless://12345678-1234-1234-1234-123456789abc@private-fixture.invalid:443?security=tls"
	for _, tc := range []struct {
		link                     string
		status, count, transport int
	}{
		{prefix + "#REDACTION_SENTINEL", 200, 1, 0},
		{prefix + "&type=fixture-unknown#REDACTION_SENTINEL", 400, 0, 1},
	} {
		body, _ := json.Marshal(map[string]any{"link": tc.link, "consent": true})
		got := controllerDispatch(&api{}, controllerRequest{Path: "api/subscription-preview", Method: "POST", Body: body})
		assertRedactedSubscriptionReply(t, got.Body)
		var reply struct {
			Diagnostic catalogDiagnostic
			Connected  bool
		}
		if err := json.Unmarshal(got.Body, &reply); err != nil || reply.Connected || got.Status != tc.status ||
			reply.Diagnostic.Importable != tc.count || reply.Diagnostic.UnsupportedTransport != tc.transport {
			t.Fatal("controller preview does not reflect catalog validation")
		}
	}
}
