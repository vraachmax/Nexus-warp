package wg

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestPairAndNormalize(t *testing.T) {
	server, client, err := GeneratePair("vpn.example.com", 51820)
	if err != nil || !strings.Contains(server, "ListenPort = 51820") {
		t.Fatalf("pair: %v", err)
	}
	normalized, err := NormalizeClient(client)
	again, repeatErr := NormalizeClient(normalized)
	if err != nil || repeatErr != nil || again != normalized {
		t.Fatalf("normalize not stable: %v / %v", err, repeatErr)
	}
	if strings.Contains(normalized, "PostUp") {
		t.Fatal("dangerous hook")
	}
}
func TestRejectShellHooksAndUnknowns(t *testing.T) {
	_, client, _ := GeneratePair("vpn.example.com", 51820)
	for _, bad := range []string{
		strings.Replace(client, "DNS = 1.1.1.1", "PostUp = touch /tmp/hacked", 1),
		client + "PreDown = evil\n",
		strings.Replace(client, "Endpoint = vpn.example.com:51820", "Endpoint = vpn.example.com:51820; echo pwned", 1),
		strings.Replace(client, "AllowedIPs = 0.0.0.0/0, ::/0", "AllowedIPs = invalid", 1),
	} {
		if _, err := NormalizeClient(bad); err == nil {
			t.Fatalf("accepted bad config: %s", bad)
		}
	}
}
func TestInvalidNames(t *testing.T) {
	for _, s := range []string{"../foo", "test.conf", "hello there", "abcdefghijklmnop"} {
		if ValidName(s) {
			t.Fatalf("accepted %q", s)
		}
	}
}
func TestInvalidHosts(t *testing.T) {
	for _, s := range []string{"evil; rm -rf", "a..b", "/path", ""} {
		if CheckHost(s) == nil {
			t.Fatalf("accepted %q", s)
		}
	}
}

func TestKeyClamping(t *testing.T) {
	private, _, err := KeyPair()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(private)
	if err != nil || len(raw) != 32 {
		t.Fatal("invalid base64")
	}
	if raw[0]&7 != 0 || raw[31]&0x80 != 0 || raw[31]&0x40 == 0 {
		t.Fatal("private key not WireGuard-clamped")
	}
}
