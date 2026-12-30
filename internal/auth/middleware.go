package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Middleware holds authentication settings.
type Middleware struct {
	token string
}

// NewMiddleware creates an Auth middleware instance.
func NewMiddleware(token string) *Middleware {
	return &Middleware{
		token: token,
	}
}

// Authenticate verifies the incoming request for a valid token.
// Supports:
// 1. Authorization: Bearer <TOKEN>
// 2. X-API-Key: <TOKEN>
// 3. Query param: ?token=<TOKEN>
// 4. URL path prefix/segment matching /mcp/<TOKEN>/...
func (m *Middleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setCanonicalClientHeaders(r)

		// Set CORS headers for all requests (essential for browser-based clients like ChatGPT Web / Gemini)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS, PUT, DELETE, HEAD")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Expose-Headers", "*")

		// Automatically disable proxy buffering in Nginx, Caddy, Cloudflare, Traefik, etc.
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Cache-Control", "no-cache, no-transform")

		// Allow CORS preflight OPTIONS requests without requiring authentication
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusOK)
			return
		}

		// Public health check endpoints bypass authentication
		if r.URL.Path == "/health" || r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}

		if m.token == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"server authentication token not configured"}`))
			return
		}

		clientToken := extractToken(r)
		if !constantTimeCompare(clientToken, m.token) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}

		next.ServeHTTP(w, r)
	})
}

const (
	CanonicalClientIPHeader      = "X-CFMCP-Client-IP"
	CanonicalClientCountryHeader = "X-CFMCP-Client-Country"
)

func remoteHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil && host != "" {
		return host
	}
	return strings.TrimSpace(remoteAddr)
}

func validForwardedIP(value string) string {
	value = strings.TrimSpace(value)
	if ip := net.ParseIP(value); ip != nil {
		return ip.String()
	}
	return ""
}

func firstForwardedIP(value string) string {
	for _, part := range strings.Split(value, ",") {
		if ip := validForwardedIP(part); ip != "" {
			return ip
		}
	}
	return ""
}

func trustedProxyPeer(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// setCanonicalClientHeaders converts proxy-controlled identity headers into
// server-owned canonical headers. Forwarded headers are trusted only when the
// immediate peer is loopback/private (the normal Cloudflare Tunnel, FRP, Nginx
// or local reverse-proxy deployment). Direct public clients cannot spoof the
// IP used for request logs.
func setCanonicalClientHeaders(r *http.Request) {
	peer := remoteHost(r.RemoteAddr)
	clientIP := peer
	country := "DIRECT"

	if trustedProxyPeer(peer) {
		country = strings.TrimSpace(r.Header.Get("CF-IPCountry"))
		if country == "" {
			country = "LOCAL"
		}

		switch {
		case validForwardedIP(r.Header.Get("CF-Connecting-IP")) != "":
			clientIP = validForwardedIP(r.Header.Get("CF-Connecting-IP"))
		case firstForwardedIP(r.Header.Get("X-Forwarded-For")) != "":
			clientIP = firstForwardedIP(r.Header.Get("X-Forwarded-For"))
		case validForwardedIP(r.Header.Get("X-Real-IP")) != "":
			clientIP = validForwardedIP(r.Header.Get("X-Real-IP"))
		}
	}

	if clientIP == "" {
		clientIP = "unknown"
	}
	r.Header.Set(CanonicalClientIPHeader, clientIP)
	r.Header.Set(CanonicalClientCountryHeader, country)
}

// ResolveClientIP returns the canonical client IP and country parsed by the
// auth middleware, with a safe fallback when called directly in tests.
func ResolveClientIP(r *http.Request) (string, string) {
	if r == nil {
		return "unknown", "LOCAL"
	}
	if canonicalIP := strings.TrimSpace(r.Header.Get(CanonicalClientIPHeader)); canonicalIP != "" {
		country := strings.TrimSpace(r.Header.Get(CanonicalClientCountryHeader))
		if country == "" {
			country = "LOCAL"
		}
		return canonicalIP, country
	}
	peer := remoteHost(r.RemoteAddr)
	if peer == "" {
		peer = "unknown"
	}
	return peer, "DIRECT"
}

// extractToken extracts token from Header, Query, or Path.
func extractToken(r *http.Request) string {
	// 1. Check Authorization Header: Bearer <TOKEN>
	authHeader := r.Header.Get("Authorization")
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}

	// 2. Check X-API-Key Header
	if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
		return apiKey
	}

	// 3. Check Query parameter ?token=<TOKEN>
	if qToken := strings.TrimSpace(r.URL.Query().Get("token")); qToken != "" {
		return qToken
	}

	// 4. Check URL path prefix: e.g., /mcp/<TOKEN>/sse or /mcp/<TOKEN>/messages
	path := r.URL.Path
	if strings.HasPrefix(path, "/mcp/") {
		parts := strings.Split(strings.TrimPrefix(path, "/mcp/"), "/")
		if len(parts) > 0 && parts[0] != "" {
			return parts[0]
		}
	}

	return ""
}

// constantTimeCompare hashes both tokens with SHA-256 before performing a
// constant-time comparison so neither token bytes nor token length leak.
func constantTimeCompare(a, b string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// SanitizeURL structurally removes credentials from request URIs before
// logging. Query parsing handles percent-encoding, while the /mcp/<token>/...
// credential segment is redacted regardless of the token's encoded spelling.
func SanitizeURL(rawURI string, token string) string {
	u, err := url.ParseRequestURI(rawURI)
	if err != nil {
		safe := rawURI
		for _, candidate := range []string{token, url.PathEscape(token), url.QueryEscape(token)} {
			if candidate != "" {
				safe = strings.ReplaceAll(safe, candidate, "[REDACTED]")
			}
		}
		return safe
	}

	path := u.Path
	if strings.HasPrefix(path, "/mcp/") {
		parts := strings.Split(path, "/")
		if len(parts) > 2 && parts[2] != "" {
			parts[2] = "[REDACTED]"
			path = strings.Join(parts, "/")
		}
	} else if token != "" {
		path = strings.ReplaceAll(path, token, "[REDACTED]")
	}

	query := u.Query()
	if _, exists := query["token"]; exists {
		query.Set("token", "[REDACTED]")
	}
	if len(query) == 0 {
		return path
	}

	encodedQuery := query.Encode()
	encodedQuery = strings.ReplaceAll(encodedQuery, url.QueryEscape("[REDACTED]"), "[REDACTED]")
	return path + "?" + encodedQuery
}
