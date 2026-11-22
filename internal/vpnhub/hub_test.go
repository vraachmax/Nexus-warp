package vpnhub

import (
	"errors"
	"testing"
)

func good(id string, ms int) Node {
	return Node{ID: id, Country: "DE", LatencyMs: ms, JitterMs: 6, PacketLossPct: 1, SuccessPct: 99.5,
		Evidence: Evidence{true, true, true, true, true, true, true}}
}
func TestInspectLinkOffline(t *testing.T) {
	cases := []struct {
		link, kind, protocol string
		ok                   bool
	}{
		{"https://vpn.example.net/sub?token=SECRET", "subscription", "https", true},
		{"vless://uuid@vpn.example.net:443?security=reality", "single-node", "vless", true},
		{"vmess://ZXhhbXBsZQ==", "single-node", "vmess", true},
		{"ss://YXNkZmdoaWo=", "single-node", "ss", true},
		{"hy2://pwd@example.net:443", "single-node", "hy2", true},
		{"http://provider.example.net/sub", "", "", false},
		{"https://localhost/private", "", "", false},
		{"https://127.0.0.1/sub", "", "", false},
		{"https://10.0.0.4/sub", "", "", false},
		{"https://[::1]/sub", "", "", false},
		{"happ://cryptoSECRET", "", "", false},
		{"file:///tmp/sub", "", "", false},
		{"https://bob:pass@vpn.example.net/sub", "", "", false},
		{"https://vpn.example.net/sub#frag", "", "", false},
	}
	for _, tt := range cases {
		d, err := InspectLink(tt.link)
		if (err == nil) != tt.ok {
			t.Fatalf("unexpected accept/reject for protocol test: %v", err)
		}
		if tt.ok && (d.Kind != tt.kind || d.Protocol != tt.protocol || d.Verified) {
			t.Fatalf("bad descriptor: %+v", d)
		}
		if err != nil && (err.Error() == tt.link || err.Error() == "SECRET") {
			t.Fatal("secret returned in error")
		}
	}
	_, err := InspectLink("happ://cryptoSECRET")
	if !errors.Is(err, ErrEncryptedHapp) {
		t.Fatalf("encrypted format must be explicit, got %v", err)
	}
}
func TestRecommendSafeNotJustFast(t *testing.T) {
	slow := good("trusted", 90)
	fast := good("unsafe", 10)
	fast.Evidence.DNSContained = false
	choice, err := SelectInitial([]Node{fast, slow}, "DE")
	if err != nil || choice.ID != "trusted" {
		t.Fatalf("selected unsafe or failed: %+v %v", choice, err)
	}
}
func TestPinNeverFailsOpen(t *testing.T) {
	p := good("pinned", 55)
	spare := good("other", 25)
	if n, e := ResolvePinned([]Node{p, spare}, "pinned", "DE"); e != nil || n.ID != "pinned" {
		t.Fatal("pin unavailable unexpectedly")
	}
	if _, e := ResolvePinned([]Node{spare}, "pinned", "DE"); !errors.Is(e, ErrPinnedUnavailable) {
		t.Fatal("silent fallback")
	}
	p.Evidence.KillSwitchVerified = false
	if _, e := ResolvePinned([]Node{p, spare}, "pinned", "DE"); !errors.Is(e, ErrPinnedUnavailable) {
		t.Fatal("unsafe pin allowed")
	}
}
func TestNoUnsafeNodes(t *testing.T) {
	n := good("n", 10)
	n.Evidence.GuestEgressVerified = false
	if _, err := SelectInitial([]Node{n}, ""); !errors.Is(err, ErrNoEligible) {
		t.Fatalf("unknown state should fail closed: %v", err)
	}
}
func TestRegionAndDuplicates(t *testing.T) {
	n := good("n", 10)
	if _, err := SelectInitial([]Node{n}, "NL"); !errors.Is(err, ErrNoEligible) {
		t.Fatal("country not enforced")
	}
	if _, err := SelectInitial([]Node{n, n}, ""); !errors.Is(err, ErrNoEligible) {
		t.Fatal("duplicate ambiguous ID allowed")
	}
	if _, err := ResolvePinned([]Node{n, n}, "n", ""); !errors.Is(err, ErrPinnedUnavailable) {
		t.Fatal("ambiguous pinned ID allowed")
	}
}
func TestScoringAndTieStable(t *testing.T) {
	a := good("b", 70)
	b := good("a", 30)
	if n, _ := SelectInitial([]Node{a, b}, ""); n.ID != "a" {
		t.Fatal("latency ranking wrong")
	}
	c := good("b", 40)
	d := good("a", 40)
	if n, _ := SelectInitial([]Node{c, d}, ""); n.ID != "a" {
		t.Fatal("unstable tie")
	}
}
