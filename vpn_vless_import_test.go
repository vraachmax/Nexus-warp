package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"nexus-connect/internal/service"
	"nexus-connect/internal/vpnhub"
)

func TestVLESSShareCaseCatalog(t *testing.T) {
	variants := []string{
		"security=TLS&encryption=none",
		strings.Replace(realityFixture, "reality", "REALITY", 1),
		"security=tLs&type=ws&path=%2FFixtureCase",
	}
	var lines []string
	for _, query := range variants {
		lines = append(lines, secureVlessFixture+"?"+query)
	}
	body := strings.Join(lines, "\r\n")
	for _, raw := range []string{body, base64.StdEncoding.EncodeToString([]byte(body))} {
		candidates, err := vpnhub.ParseCatalogBody(raw)
		if err != nil {
			t.Fatal("cannot read synthetic share list")
		}
		_, rows, diag := evaluateCatalog(candidates, true)
		if diag.Format != "share-links" || diag.Importable != 3 || diag.Skipped != 0 || len(rows) != 3 {
			t.Fatalf("valid list: importable=%d skipped=%d unsupportedSecurity=%d", diag.Importable, diag.Skipped, diag.UnsupportedSecurity)
		}
	}
	for i, line := range lines {
		canonical := strings.NewReplacer("=TLS", "=tls", "=REALITY", "=reality", "=tLs", "=tls").Replace(line)
		_, want, expected, _, err := loadNodeCatalog(context.Background(), t.TempDir(), canonical, false, true)
		if err != nil || len(expected) != 1 {
			t.Fatal("invalid lowercase control")
		}
		_, got, actual, _, err := loadNodeCatalog(context.Background(), t.TempDir(), line, false, true)
		if err != nil || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(actual, expected) {
			t.Fatalf("case changed normalized node, key or ID: %d", i)
		}
		request, _ := json.Marshal(map[string]any{"link": line, "consent": true})
		response := controllerDispatch(&api{}, controllerRequest{Path: "api/subscription-preview", Method: "POST", Body: request})
		assertRedactedSubscriptionReply(t, response.Body)
		var reply struct{ Diagnostic catalogDiagnostic }
		if response.Status != 200 || json.Unmarshal(response.Body, &reply) != nil || reply.Diagnostic.Importable != 1 || reply.Diagnostic.Skipped != 0 {
			t.Fatal("preview diverged from import")
		}
	}
}

func TestVLESSShareScopedImportRejections(t *testing.T) {
	app := &api{service: &service.Service{Root: t.TempDir()}}
	for _, tc := range []struct{ name, query, category string }{
		{"unknown mode", "security=REDACTION_SENTINEL", "unsupportedSecurity"},
		{"unknown encryption", "security=tls&encryption=REDACTION_SENTINEL", "unsupportedEncryption"},
		{"xhttp encryption", "security=tls&type=xhttp&encryption=REDACTION_SENTINEL", "unsupportedEncryption"},
		{"repeated encryption", "security=tls&encryption=none&encryption=REDACTION_SENTINEL", "malformedParameters"},
		{"ambiguous case", "security=TLS&security=none", "malformedParameters"},
		{"unicode long s", "security=tl%C5%BF", "unsupportedSecurity"},
		{"extra whitespace", "security=TLS%20", "unsupportedSecurity"},
		{"plain", "security=none", "unprotectedSecurity"},
		{"unsafe option", "security=TLS&allowInsecure=true", "incompatibleCertificateOptions"},
		{"missing reality data", "security=REALITY", "malformedParameters"},
		{"invalid reality grpc key", "security=REALITY&type=grpc&serviceName=fixture&mode=multi&sni=private-fixture.invalid&pbk=REDACTION_SENTINEL", "malformedParameters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request, _ := json.Marshal(map[string]any{"action": "import", "link": secureVlessFixture + "?" + tc.query + "#REDACTION_SENTINEL", "deviceID": false, "consent": true})
			response := controllerDispatchScoped(app, controllerRequest{Path: "api/vpn-catalog", Method: "POST", Body: request}, "fixture-owner")
			assertRedactedSubscriptionReply(t, response.Body)
			var reply struct {
				Code       string
				Diagnostic map[string]any
			}
			if response.Status != 400 || json.Unmarshal(response.Body, &reply) != nil || reply.Code != "catalog-content" || reply.Diagnostic["importable"] != float64(0) || reply.Diagnostic["skipped"] != float64(1) || reply.Diagnostic[tc.category] != float64(1) {
				t.Fatalf("expected one rejection classified as %s, HTTP %d", tc.category, response.Status)
			}
			if tc.category == "unsupportedEncryption" && reply.Diagnostic["unsupportedSecurity"] != float64(1) {
				t.Fatal("old client must still see one security rejection")
			}
			if tc.category != "unsupportedEncryption" && reply.Diagnostic["unsupportedEncryption"] != nil {
				t.Fatal("unrelated encryption warning")
			}
		})
	}
}
