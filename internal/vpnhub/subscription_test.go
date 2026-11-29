package vpnhub

import (
	"context"
	"encoding/base64"
	"net/netip"
	"strings"
	"testing"
)

func TestPublicAddress(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "10.1.1.1", "100.64.0.1", "169.254.169.254", "::ffff:192.168.1.1", "64:ff9b::a00:1", "2002:0a00:0001::1", "192.0.2.1", "198.19.0.1", "ff02::1"} {
		if PublicAddress(netip.MustParseAddr(s)) {
			t.Fatal("unsafe address accepted", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !PublicAddress(netip.MustParseAddr(s)) {
			t.Fatal("public address rejected", s)
		}
	}
}
func TestSubscriptionPreview(t *testing.T) {
	raw := "vless://secret@example.net:443\r\ntrojan://secret@example.net:443"
	for _, s := range []string{raw, base64.StdEncoding.EncodeToString([]byte(raw))} {
		got, e := PreviewSubscription(s)
		if e != nil || got["vless"] != 1 || got["trojan"] != 1 {
			t.Fatal(got, e)
		}
	}
	for _, s := range []string{"", `{"outbounds":[]}`, "https://example.com/nested", "happ://cryptoSECRET", strings.Repeat("x", maxSubscription+1), strings.Repeat("vless://secret@example.net:443\n", 1001)} {
		if _, e := PreviewSubscription(s); e == nil {
			t.Fatal("invalid subscription accepted")
		}
	}
}
func TestFetchRejectsLocalAndRedacts(t *testing.T) {
	for _, s := range []string{"https://127.0.0.1/SECRET", "https://[::1]/SECRET", "https://100.64.0.1/SECRET"} {
		_, e := FetchPreview(context.Background(), s, "")
		if e == nil || strings.Contains(e.Error(), "SECRET") {
			t.Fatal("unsafe fetch or secret disclosure")
		}
	}
}

func TestProviderDeviceIdentity(t *testing.T) {
	root := t.TempDir()
	first, e := deviceID(root, "https://provider.example/sub/a")
	if e != nil {
		t.Fatal(e)
	}
	again, e := deviceID(root, "https://provider.example/sub/b")
	if e != nil || first != again || len(first) != 32 {
		t.Fatal("device identity changed")
	}
	other, e := deviceID(root, "https://other.example/sub/a")
	if e != nil || first == other {
		t.Fatal("shared provider identity")
	}
	if _, e := PreviewSubscription("vless://test@127.0.0.1:443?security=none#Missing%20HWID"); e == nil {
		t.Fatal("counted device registration notice as a node")
	}
}

func TestDeviceLimitResponse(t *testing.T) {
	raw := "vless://test@127.0.0.1:443?security=none#❌ Достигнут лимит устройств (4/4)"
	_, err := PreviewSubscription(base64.StdEncoding.EncodeToString([]byte(raw)))
	if err == nil || !strings.Contains(err.Error(), "лимит устройств") {
		t.Fatalf("unexpected result: %v", err)
	}
}
func TestMixedSubscription(t *testing.T) {
	nodes, err := PreviewSubscription("\ufeffmetadata\nvless://demo@example.org:443?security=tls\nother://unsupported")
	if err != nil || nodes["vless"] != 1 {
		t.Fatal(nodes, err)
	}
}
