package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsSubscriptionStorage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "subscription.dpapi")
	for _, secret := range []string{"https://provider.example/test-one", "trojan://test-two@example.org:443"} {
		blob, err := protectLink([]byte(secret), false)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(blob, []byte(secret)) {
			t.Fatal("secret stored as plaintext")
		}
		if err = writeSubscription(path, blob); err != nil {
			t.Fatal(err)
		}
		saved, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		plain, err := protectLink(saved, true)
		if err != nil || string(plain) != secret {
			t.Fatal("DPAPI round trip")
		}
		saved[len(saved)-1] ^= 1
		if _, err := protectLink(saved, true); err == nil {
			t.Fatal("accepted corrupted data")
		}
	}
}
