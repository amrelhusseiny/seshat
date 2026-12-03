package server

import (
	"net/http"
	"strings"
)

// securityHeaders sets conservative defaults on every response. Handlers may
// still override them: the file server replaces the content security policy
// with a stricter one for attachments.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		// Same-origin framing keeps share pages usable while stopping another
		// site from overlaying the interface (clickjacking).
		header.Set("X-Frame-Options", "SAMEORIGIN")
		header.Set("Content-Security-Policy", "frame-ancestors 'self'; object-src 'none'; base-uri 'self'")
		header.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
			// Ignored by browsers over plain HTTP, so a spoofed header is
			// harmless; it only takes effect on a genuinely secure connection.
			header.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
