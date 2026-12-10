package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const (
	secureVlessFixture = "vless://12345678-1234-1234-1234-123456789abc@private-fixture.invalid:443"
	// RFC 7748 X25519 public test vector, never a provider key.
	realityFixtureKey = "hSDwCYkwp1R0i33ctD73Wg2_Og0mOBr066SpjqqbTmo"
	realityFixture    = "security=reality&sni=private-fixture.invalid&pbk=" + realityFixtureKey + "&sid=0123"
)

func TestVLESSOptionalEmptyCertificatePin(t *testing.T) {
	for _, tc := range []struct{ mode, query string }{
		{"tls", "security=tls&sni=private-fixture.invalid"},
		{"reality", realityFixture},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			base := secureVlessFixture + "?" + tc.query
			absent, err := desktopNode(base)
			if err != nil {
				t.Fatal("omitted pin control rejected")
			}
			empty, err := desktopNode(base + "&pcs=")
			if err != nil || !reflect.DeepEqual(absent, empty) {
				t.Fatal("one explicit empty pin must be equivalent to an absent pin")
			}
			_, rows, rejected := catalogNodes([]string{base, base + "&pcs="}, true)
			if len(rows) != 1 || rejected.total() != 0 {
				t.Fatal("omitted and empty pins should have the same catalog identity")
			}
			out, err := xrayOutbound(empty)
			if err != nil {
				t.Fatal("secure configuration did not translate")
			}
			settings := out["streamSettings"].(map[string]any)
			if settings["security"] != tc.mode || empty["skip-cert-verify"] != false {
				t.Fatal("transport security changed")
			}
			if tc.mode == "tls" {
				tls := settings["tlsSettings"].(map[string]any)
				if _, pinned := tls["pinnedPeerCertSha256"]; pinned || tls["allowInsecure"] != false ||
					tls["serverName"] != "private-fixture.invalid" {
					t.Fatal("empty pin altered standard TLS certificate validation")
				}
			} else {
				reality := settings["realitySettings"].(map[string]any)
				if _, hasTLS := settings["tlsSettings"]; hasTLS || reality["publicKey"] != realityFixtureKey ||
					reality["shortId"] != "0123" || reality["serverName"] != "private-fixture.invalid" {
					t.Fatal("empty pin altered REALITY peer verification")
				}
			}
		})
	}
}

func TestVLESSCertificatePinAndSecurityRejections(t *testing.T) {
	const pin = "bbbbaaaa1111222233334444555566667777888899990000aaaabbbbccccdddd"
	colonPin := strings.Join([]string{pin[:2], pin[2:4], pin[4:]}, ":")
	pinned, err := desktopNode(secureVlessFixture + "?security=tls&pcs=" + colonPin)
	if err != nil || pinned["fingerprint"] != pin {
		t.Fatal("configured TLS pin was dropped")
	}
	out, err := xrayOutbound(pinned)
	if err != nil {
		t.Fatal("pinned TLS configuration rejected")
	}
	tls := out["streamSettings"].(map[string]any)["tlsSettings"].(map[string]any)
	if tls["pinnedPeerCertSha256"] != pin || tls["allowInsecure"] != false {
		t.Fatal("configured TLS pin did not reach Xray")
	}

	cases := []struct {
		name, query string
		want        catalogRejections
	}{
		{"omitted security", "pcs=", catalogRejections{UnprotectedSecurity: 1}},
		{"empty security", "security=&pcs=", catalogRejections{UnprotectedSecurity: 1}},
		{"explicit plaintext", "security=none&pcs=", catalogRejections{UnprotectedSecurity: 1}},
		{"unknown security", "security=REDACTION_SENTINEL&pcs=", catalogRejections{UnsupportedSecurity: 1}},
		{"repeated security", "security=tls&security=none&pcs=", catalogRejections{MalformedParameters: 1}},
		{"duplicate empty TLS pin", "security=tls&pcs=&pcs=", catalogRejections{IncompatibleCertificateOptions: 1}},
		{"duplicate empty REALITY pin", realityFixture + "&pcs=&pcs=", catalogRejections{IncompatibleCertificateOptions: 1}},
		{"conflicting duplicate TLS pin", "security=tls&pcs=&pcs=" + pin, catalogRejections{IncompatibleCertificateOptions: 1}},
		{"invalid pin", "security=tls&pcs=REDACTION_SENTINEL", catalogRejections{IncompatibleCertificateOptions: 1}},
		{"space is not an empty pin", "security=tls&pcs=%20", catalogRejections{IncompatibleCertificateOptions: 1}},
		{"REALITY with TLS pin", realityFixture + "&pcs=" + pin, catalogRejections{IncompatibleCertificateOptions: 1}},
		{"REALITY with incompatible option", realityFixture + "&pcs=&vcn=REDACTION_SENTINEL", catalogRejections{IncompatibleCertificateOptions: 1}},
		{"TLS with REALITY key", "security=tls&pcs=&pbk=" + realityFixtureKey, catalogRejections{IncompatibleCertificateOptions: 1}},
		{"TLS insecure option", "security=tls&pcs=&allowInsecure=true", catalogRejections{IncompatibleCertificateOptions: 1}},
		{"gRPC keeps the certificate reason", "security=tls&type=grpc&serviceName=fixture&pcs=&pcs=", catalogRejections{IncompatibleCertificateOptions: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, _ := json.Marshal(map[string]any{
				"link": secureVlessFixture + "?" + tc.query + "#REDACTION_SENTINEL", "consent": true,
			})
			response := controllerDispatch(&api{}, controllerRequest{Path: "api/subscription-preview", Method: "POST", Body: body})
			assertRedactedSubscriptionReply(t, response.Body)
			for _, secret := range []string{pin, realityFixtureKey} {
				if strings.Contains(string(response.Body), secret) {
					t.Fatal("diagnostic exposed synthetic verification material")
				}
			}
			var reply struct{ Diagnostic catalogDiagnostic }
			if response.Status != 400 || json.Unmarshal(response.Body, &reply) != nil ||
				reply.Diagnostic.Importable != 0 || reply.Diagnostic.Skipped != 1 || reply.Diagnostic.catalogRejections != tc.want {
				t.Fatal("unexpected fixed redacted rejection category")
			}
		})
	}
}
