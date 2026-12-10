package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"nexus-connect/internal/vpnhub"
)

const grpcFixtureBase = "vless://12345678-1234-1234-1234-123456789abc@private-fixture.invalid:443"

func TestVLESSGRPCPinnedXrayMode(t *testing.T) {
	const service = "/fixture/path/Multi%Endpoint"
	base := grpcFixtureBase + "?security=tls&type=grpc&serviceName=%2Ffixture%2Fpath%2FMulti%25Endpoint"
	ids := map[string]string{}
	for _, mode := range []string{"", "&mode=gun", "&mode=multi"} {
		t.Run(mode, func(t *testing.T) {
			node, err := desktopNode(base + mode)
			if err != nil || selectTunEngine(node) != "xray" {
				t.Fatal("supported gRPC profile unavailable")
			}
			isMulti := mode == "&mode=multi"
			out, err := xrayOutbound(node)
			if err != nil {
				t.Fatal("Xray config rejected")
			}
			stream := out["streamSettings"].(map[string]any)
			settings := stream["grpcSettings"].(map[string]any)
			multi, hasMulti := settings["multiMode"]
			if settings["serviceName"] != service || hasMulti != isMulti || isMulti && multi != true ||
				stream["network"] != "grpc" || stream["security"] != "tls" {
				t.Fatal("gRPC service/mode or TLS changed during translation")
			}
			nodes, rows, rejected := catalogNodes([]string{base + mode}, true)
			if len(rows) != 1 || len(nodes) != 1 || rejected.total() != 0 {
				t.Fatal("VPN Hub did not catalogue the supported profile")
			}
			ids[mode] = rows[0]["id"]
			if isMulti {
				_, _, workspaceRejected := catalogNodes([]string{base + mode}, false)
				if _, err := tunConfig(node, "127.0.0.1:1", "fixture", false); !errors.Is(err, errUnsupportedCatalogTransport) ||
					workspaceRejected.UnsupportedTransport != 1 {
					t.Fatal("Xray gRPC multi could be sent to a different engine")
				}
			}
		})
	}
	if ids[""] != ids["&mode=gun"] || ids[""] == ids["&mode=multi"] {
		t.Fatal("default gun identity changed or multi collapsed to gun")
	}
}

func TestVLESSGRPCRejectedOptionsRedacted(t *testing.T) {
	base := grpcFixtureBase + "?type=grpc&security=tls"
	cases := []struct {
		name, link string
		want       error
	}{
		{"missing service name", base + "&mode=multi", errMalformedCatalogParameters},
		{"blank service name", base + "&serviceName=%20&mode=multi", errMalformedCatalogParameters},
		{"missing transport", grpcFixtureBase + "?security=tls&serviceName=fixture&mode=multi", errMalformedCatalogParameters},
		{"missing port", strings.Replace(base, ":443?", "?", 1) + "&serviceName=fixture", errMalformedCatalogParameters},
		{"missing identity", strings.Replace(base, "12345678-1234-1234-1234-123456789abc@", "", 1) + "&serviceName=fixture", errMalformedCatalogParameters},
		{"malformed identity", strings.Replace(base, "12345678-1234-1234-1234-123456789abc", strings.Repeat("z", 36), 1) + "&serviceName=fixture&mode=multi", errMalformedCatalogParameters},
		{"blank mode", base + "&serviceName=fixture&mode=", errMalformedCatalogParameters},
		{"ambiguous mode", base + "&serviceName=fixture&mode=gun&mode=multi", errMalformedCatalogParameters},
		{"missing security", grpcFixtureBase + "?type=grpc&serviceName=fixture&mode=multi", errUnprotectedCatalogSecurity},
		{"explicit plaintext", grpcFixtureBase + "?type=grpc&security=none&serviceName=fixture&mode=multi", errUnprotectedCatalogSecurity},
		{"unsupported security", grpcFixtureBase + "?type=grpc&security=REDACTION_SENTINEL&serviceName=fixture", errUnsupportedCatalogSecurity},
		{"missing reality key", grpcFixtureBase + "?type=grpc&security=reality&sni=private-fixture.invalid&serviceName=fixture", errMalformedCatalogParameters},
		{"unsupported encryption", base + "&serviceName=fixture&mode=multi&encryption=REDACTION_SENTINEL", errUnsupportedCatalogSecurity},
		{"unsupported mode", base + "&serviceName=fixture&mode=guna", errUnsupportedCatalogTransport},
		{"unsupported authority", base + "&serviceName=fixture&mode=multi&authority=REDACTION_SENTINEL", errUnsupportedCatalogTransport},
		{"unsupported option", base + "&serviceName=fixture&mode=multi&custom=REDACTION_SENTINEL", errUnsupportedCatalogTransport},
		{"udp would choose another engine", base + "&serviceName=fixture&mode=multi&udp=false", errUnsupportedCatalogTransport},
	}
	var lines []string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			line := tc.link + "#REDACTION_SENTINEL"
			if _, err := desktopNode(line); !errors.Is(err, tc.want) {
				t.Fatal("unexpected fixed rejection category")
			}
			body, _ := json.Marshal(map[string]any{"link": line, "consent": true})
			result := controllerDispatch(&api{}, controllerRequest{Path: "api/subscription-preview", Method: "POST", Body: body})
			assertRedactedSubscriptionReply(t, result.Body)
			var reply struct{ Diagnostic catalogDiagnostic }
			if result.Status != 400 || json.Unmarshal(result.Body, &reply) != nil ||
				reply.Diagnostic.Importable != 0 || reply.Diagnostic.Skipped != 1 ||
				reply.Diagnostic.ParseSkipped != 0 {
				t.Fatal("direct preview did not identify one canonical rejection")
			}
			switch tc.want {
			case errMalformedCatalogParameters:
				if reply.Diagnostic.MalformedParameters != 1 {
					t.Fatal("missing malformed category")
				}
			case errUnprotectedCatalogSecurity:
				if reply.Diagnostic.UnprotectedSecurity != 1 {
					t.Fatal("missing unprotected security category")
				}
			case errUnsupportedCatalogSecurity:
				if reply.Diagnostic.UnsupportedSecurity != 1 {
					t.Fatal("missing security category")
				}
			case errUnsupportedCatalogTransport:
				if reply.Diagnostic.UnsupportedTransport != 1 {
					t.Fatal("missing transport category")
				}
			}
		})
		lines = append(lines, tc.link)
	}
	lines = append(lines, "unsupported://REDACTION_SENTINEL", base+"&serviceName=fixture&mode=multi")
	candidates, err := vpnhub.ParseCatalogBody(strings.Join(lines, "\n"))
	if err != nil {
		t.Fatal("fixture not recognized")
	}
	_, _, diagnostic := evaluateCatalog(candidates, true)
	if diagnostic.Importable != 1 || diagnostic.Skipped != len(cases)+1 || diagnostic.ParseSkipped != 1 ||
		diagnostic.MalformedParameters+diagnostic.UnprotectedSecurity+diagnostic.UnsupportedSecurity+diagnostic.UnsupportedTransport != len(cases) {
		t.Fatal("subscription classified parse-time skips and canonical rejections incorrectly")
	}
}
