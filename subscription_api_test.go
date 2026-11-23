package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubscriptionAPIGuards(t *testing.T) {
	a := &api{token: "local-test-token"}
	for _, tt := range []struct {
		method, token, body string
		want                int
	}{
		{"POST", "", `{"link":"https://example.com/SECRET","consent":true}`, 401},
		{"GET", "local-test-token", "", 405},
		{"POST", "local-test-token", `{"link":"https://example.com/SECRET","consent":false}`, 400},
		{"POST", "local-test-token", `{"link":"https://127.0.0.1/SECRET","consent":true}`, 400},
		{"POST", "local-test-token", `{"SECRET":true}`, 400},
	} {
		r := httptest.NewRequest(tt.method, "/api/subscription-preview", strings.NewReader(tt.body))
		r.Header.Set("X-Nexus-Token", tt.token)
		w := httptest.NewRecorder()
		a.protected(a.subscriptionPreview).ServeHTTP(w, r)
		if w.Code != tt.want {
			t.Fatalf("got %d want %d", w.Code, tt.want)
		}
		if strings.Contains(w.Body.String(), "SECRET") {
			t.Fatal("secret leaked")
		}
		if w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Fatal("invalid content type")
		}
	}
}
