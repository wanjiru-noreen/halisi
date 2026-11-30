package middleware_test

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wanjiru-noreen/halisi/internal/middleware"
)

func TestSecurityHeaders(t *testing.T) {
	handler := middleware.SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	handler.ServeHTTP(rec, req)

	expectedHeaders := map[string]string{
		"Content-Security-Policy":   "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'",
		"X-Content-Type-Options":    "nosniff",
		"Referrer-Policy":           "same-origin",
		"X-Frame-Options":           "DENY",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
	}

	for header, expectedValue := range expectedHeaders {
		if got := rec.Header().Get(header); got != expectedValue {
			t.Errorf("expected header %q = %q, got %q", header, expectedValue, got)
		}
	}

	t.Run("omits HSTS over plain HTTP and unexpected X-Forwarded-Proto", func(t *testing.T) {
		for _, proto := range []string{"", "http", "ftp"} {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			if proto != "" {
				r.Header.Set("X-Forwarded-Proto", proto)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if got := w.Header().Get("Strict-Transport-Security"); got != "" {
				t.Errorf("proto=%q: expected no HSTS header, got %q", proto, got)
			}
		}
	})

	t.Run("emits HSTS on direct TLS", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.TLS = &tls.ConnectionState{}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if got := w.Header().Get("Strict-Transport-Security"); got != "max-age=63072000; includeSubDomains" {
			t.Errorf("expected HSTS header on direct TLS, got %q", got)
		}
	})
}
