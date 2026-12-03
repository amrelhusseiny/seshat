package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

// globalSecurityHeaderNames is shared with the HTTP compatibility snapshots,
// which predate these defaults.
var globalSecurityHeaderNames = []string{
	"X-Content-Type-Options",
	"X-Frame-Options",
	"Content-Security-Policy",
	"Referrer-Policy",
	"Permissions-Policy",
	"Strict-Transport-Security",
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := securityHeaders(ok)

	request := httptest.NewRequest(http.MethodGet, "/", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	expected := map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"X-Frame-Options":         "SAMEORIGIN",
		"Content-Security-Policy": "frame-ancestors 'self'; object-src 'none'; base-uri 'self'",
		"Referrer-Policy":         "strict-origin-when-cross-origin",
	}
	for name, value := range expected {
		if got := recorder.Header().Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
	if got := recorder.Header().Get("Strict-Transport-Security"); got != "" {
		t.Errorf("HSTS on plain HTTP = %q, want empty", got)
	}

	// A handler that sets its own policy keeps it: the file server sends a
	// stricter policy for attachments.
	override := securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
	}))
	recorder = httptest.NewRecorder()
	override.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := recorder.Header().Get("Content-Security-Policy"); got != "default-src 'none'" {
		t.Errorf("content security policy = %q, want the handler value", got)
	}

	// HSTS is set for a TLS connection and behind a proxy that terminates TLS.
	tlsRequest := httptest.NewRequest(http.MethodGet, "/", nil)
	tlsRequest.TLS = &tls.ConnectionState{}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, tlsRequest)
	if got := recorder.Header().Get("Strict-Transport-Security"); got == "" {
		t.Error("HSTS missing on a TLS request")
	}

	forwarded := httptest.NewRequest(http.MethodGet, "/", nil)
	forwarded.Header.Set("X-Forwarded-Proto", "https")
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, forwarded)
	if got := recorder.Header().Get("Strict-Transport-Security"); got == "" {
		t.Error("HSTS missing behind an HTTPS proxy")
	}
}
