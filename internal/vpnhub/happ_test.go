package vpnhub

import (
	"context"
	"testing"
)

func TestHappImports(t *testing.T) {
	for input, want := range map[string]string{
		"happ://add/https://example.org/s?k=a+b%2Bc":           "https://example.org/s?k=a+b%2Bc",
		"happ://add/https%3A%2F%2Fexample.org%2Fs%3Fk%3Da%2Bb": "https://example.org/s?k=a+b",
		"HAPP://crypt5/dummy":                                  "happ://crypt5/dummy",
	} {
		got, e := NormalizeImport(input)
		if e != nil || got != want {
			t.Fatal("unexpected normalization")
		}
	}
	for _, input := range []string{"happ://routing/off", "happ://add/file:///tmp/local", "happ://add/https://localhost/sub", "happ://add/https%3A%2F%2Fexample.org%2F%0D%0A", "happ://add/happ://add/https://example.org", "happ://crypt4/"} {
		if _, e := NormalizeImport(input); e == nil {
			t.Fatal("accepted invalid input")
		}
	}
	for _, s := range []string{"hy2://demo@example.org:443", "happ://add/socks5://127.0.0.1:10808"} {
		r, e := FetchPreview(context.Background(), s, "")
		if e != nil || len(r) != 1 {
			t.Fatal("direct node preview")
		}
	}
}
