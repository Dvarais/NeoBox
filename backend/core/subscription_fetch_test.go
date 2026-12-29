package core

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchSubscriptionBodyWithInfo_RejectsNon2xxStatus(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte("error body"))
		}))
		_, _, err := fetchSubscriptionBodyWithInfo(context.Background(), srv.Client(), srv.URL, "NeoBox-Test")
		srv.Close()
		if err == nil {
			t.Fatalf("HTTP %d: expected error from fetchSubscriptionBodyWithInfo, got nil", status)
		}
		if !strings.Contains(err.Error(), http.StatusText(status)) && !strings.Contains(err.Error(), "HTTP") {
			t.Errorf("HTTP %d: expected informative HTTP status error, got %v", status, err)
		}
	}
}

func TestParseSubscriptionBody_Base64LineMustBeProxyLink(t *testing.T) {
	// Line containing a base64-encoded non-proxy URL (https://...) must NOT be accepted.
	nonProxy := base64.StdEncoding.EncodeToString([]byte("https://example.com/not-a-proxy"))
	if _, err := parseSubscriptionBody([]byte(nonProxy), nil); err == nil {
		t.Fatal("expected non-proxy base64 URL to be rejected")
	}

	// Mixed lines: one base64-encoded non-proxy URL and one base64-encoded valid vless link.
	validLine := "vless://11111111-2222-3333-4444-555555555555@example.com:443#node"
	mixed := nonProxy + "\n" + base64.StdEncoding.EncodeToString([]byte(validLine))
	payload, err := parseSubscriptionBody([]byte(mixed), nil)
	if err != nil {
		t.Fatalf("expected valid line to succeed, got %v", err)
	}
	if len(payload.Links) != 1 || payload.Links[0] != validLine {
		t.Fatalf("got links %v, want [%q]", payload.Links, validLine)
	}
}
