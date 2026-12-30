package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/Syntheticlight/CFmcp/internal/cf"
)

const (
	RoleAdmin    = "admin"
	RoleReadOnly = "readonly"

	CanonicalClientIPHeader      = "X-CFMCP-Client-IP"
	CanonicalClientCountryHeader = "X-CFMCP-Client-Country"
	CanonicalCFRayHeader         = "X-CFMCP-CF-Ray"
	CanonicalAuthRoleHeader      = "X-CFMCP-Auth-Role"
	CanonicalCFIdentityHeader    = "X-CFMCP-CF-Identity"
)

// Options configures authentication and RBAC for the middleware.
type Options struct {
	AdminToken     string
	ReadOnlyToken  string
	AccessVerifier *cf.AccessVerifier
	AccessRequired bool
}

// RequestMeta holds server-owned request metadata parsed by the auth middleware.
type RequestMeta struct {
	ClientIP   string
	Country    string
	CFRay      string
	Role       string
	CFIdentity string
}

// Middleware holds authentication settings.
type Middleware struct {
	adminToken     string
	readOnlyToken  string
	accessVerifier *cf.AccessVerifier
	accessRequired bool
}

// NewMiddleware creates a basic admin-token-only Auth middleware instance.
func NewMiddleware(token string) *Middleware {
	return NewMiddlewareWithOptions(Options{AdminToken: token})
}

// NewMiddlewareWithOptions creates an Auth middleware with optional read-only
// token RBAC and Cloudflare Access Zero Trust JWT verification.
func NewMiddlewareWithOptions(opts Options) *Middleware {
	return &Middleware{
		adminToken:     strings.TrimSpace(opts.AdminToken),
		readOnlyToken:  strings.TrimSpace(opts.ReadOnlyToken),
		accessVerifier: opts.AccessVerifier,
		accessRequired: opts.AccessRequired,
	}
}

// Authenticate verifies incoming requests against Cloudflare Access JWT and/or
// configured admin/readonly tokens.
func (m *Middleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setCanonicalClientHeaders(r)
		r.Header.Del(CanonicalAuthRoleHeader)
		r.Header.Del(CanonicalCFIdentityHeader)

		// Set CORS headers for browser-based MCP clients (ChatGPT Web, Gemini)
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS, PUT, DELETE, HEAD")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		w.Header().Set("Access-Control-Expose-Headers", "*")

		// Disable proxy buffering in Cloudflare, Nginx, Caddy, Traefik, etc.
		w.Header().Set("X-Accel-Buffering", "no")
		w.Header().Set("Cache-Control", "no-cache, no-transform")

		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusOK)
			return
		}

		// Public zero-leakage health endpoints bypass authentication
		if r.URL.Path == "/health" || r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}

		hasTokens := m.adminToken != "" || m.readOnlyToken != ""
		if !hasTokens && m.accessVerifier == nil {
			writeJSONError(w, http.StatusInternalServerError, "server authentication is not configured")
			return
		}

		// Verify Cloudflare Access JWT when configured.
		var cfClaims *cf.AccessClaims
		if m.accessVerifier != nil {
			if claims, err := m.accessVerifier.VerifyRequest(r); err == nil {
				cfClaims = claims
			} else if m.accessRequired {
				writeJSONError(w, http.StatusUnauthorized, "unauthorized: valid Cloudflare Access JWT required")
				return
			}
		} else if m.accessRequired {
			writeJSONError(w, http.StatusInternalServerError, "Cloudflare Access is required but verifier is not configured")
			return
		}

		clientToken := extractToken(r)
		role := m.matchTokenRole(clientToken)

		switch {
		case m.accessRequired:
			// CF Access already succeeded above. If tokens are configured, require one too.
			if hasTokens && role == "" {
				writeJSONError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			if role == "" {
				role = RoleAdmin
			}
		case cfClaims != nil && role == "":
			// Optional CF Access mode: a valid CF Access JWT alone grants admin access.
			role = RoleAdmin
		case role == "":
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}

		r.Header.Set(CanonicalAuthRoleHeader, role)
		if cfClaims != nil && cfClaims.Identity() != "" {
			r.Header.Set(CanonicalCFIdentityHeader, cfClaims.Identity())
		}

		next.ServeHTTP(w, r)
	})
}

func (m *Middleware) matchTokenRole(clientToken string) string {
	if clientToken == "" {
		return ""
	}
	if m.adminToken != "" && constantTimeCompare(clientToken, m.adminToken) {
		return RoleAdmin
	}
	if m.readOnlyToken != "" && constantTimeCompare(clientToken, m.readOnlyToken) {
		return RoleReadOnly
	}
	return ""
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + msg + `"}`))
}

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

func sanitizeHeaderValue(value string, maxLen int) string {
	v := strings.TrimSpace(value)
	if len(v) > maxLen {
		v = v[:maxLen]
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, v)
}

func setCanonicalClientHeaders(r *http.Request) {
	peer := remoteHost(r.RemoteAddr)
	clientIP := peer
	country := "DIRECT"
	cfRay := ""

	if trustedProxyPeer(peer) {
		country = sanitizeHeaderValue(r.Header.Get("CF-IPCountry"), 16)
		if country == "" {
			country = "LOCAL"
		}
		cfRay = sanitizeHeaderValue(r.Header.Get("CF-Ray"), 64)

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
	if cfRay != "" {
		r.Header.Set(CanonicalCFRayHeader, cfRay)
	} else {
		r.Header.Del(CanonicalCFRayHeader)
	}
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

// ResolveRequestMeta extracts canonical request metadata from MCP tool headers.
func ResolveRequestMeta(header http.Header) RequestMeta {
	if header == nil {
		return RequestMeta{ClientIP: "local", Country: "LOCAL", Role: RoleAdmin}
	}
	meta := RequestMeta{
		ClientIP:   strings.TrimSpace(header.Get(CanonicalClientIPHeader)),
		Country:    strings.TrimSpace(header.Get(CanonicalClientCountryHeader)),
		CFRay:      strings.TrimSpace(header.Get(CanonicalCFRayHeader)),
		Role:       strings.TrimSpace(header.Get(CanonicalAuthRoleHeader)),
		CFIdentity: strings.TrimSpace(header.Get(CanonicalCFIdentityHeader)),
	}
	if meta.ClientIP == "" {
		meta.ClientIP = "local"
	}
	if meta.Country == "" {
		meta.Country = "LOCAL"
	}
	if meta.Role == "" {
		// Direct unit test calls bypass HTTP middleware and default to admin.
		meta.Role = RoleAdmin
	}
	return meta
}

// extractToken extracts token from Header, Query, or Path.
func extractToken(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "bearer ") {
		return strings.TrimSpace(authHeader[7:])
	}

	if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
		return apiKey
	}

	if qToken := strings.TrimSpace(r.URL.Query().Get("token")); qToken != "" {
		return qToken
	}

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

// SanitizeURL structurally removes credentials from request URIs before logging.
func SanitizeURL(rawURI string, secrets ...string) string {
	u, err := url.ParseRequestURI(rawURI)
	if err != nil {
		safe := rawURI
		for _, token := range secrets {
			for _, candidate := range []string{token, url.PathEscape(token), url.QueryEscape(token)} {
				if candidate != "" {
					safe = strings.ReplaceAll(safe, candidate, "[REDACTED]")
				}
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
	} else {
		for _, token := range secrets {
			if token != "" {
				path = strings.ReplaceAll(path, token, "[REDACTED]")
			}
		}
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
