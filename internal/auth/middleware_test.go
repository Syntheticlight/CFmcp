package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Syntheticlight/CFmcp/internal/cf"
)

func TestAuthenticate(t *testing.T) {
	secretToken := "super-secret-high-entropy-token-12345"
	mw := NewMiddleware(secretToken)

	handler := mw.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"success"}`))
	}))

	tests := []struct {
		name           string
		path           string
		headerKey      string
		headerVal      string
		expectedStatus int
	}{
		{"health check unauthenticated", "/health", "", "", http.StatusOK},
		{"healthz check unauthenticated", "/healthz", "", "", http.StatusOK},
		{"no token provided", "/sse", "", "", http.StatusUnauthorized},
		{"unauthenticated protected path", "/admin", "", "", http.StatusUnauthorized},
		{"invalid bearer token", "/sse", "Authorization", "Bearer wrong-token", http.StatusUnauthorized},
		{"valid bearer token", "/sse", "Authorization", "Bearer " + secretToken, http.StatusOK},
		{"valid lowercase bearer token", "/sse", "Authorization", "bearer " + secretToken, http.StatusOK},
		{"valid X-API-Key token", "/mcp", "X-API-Key", secretToken, http.StatusOK},
		{"invalid X-API-Key token", "/mcp", "X-API-Key", "short", http.StatusUnauthorized},
		{"valid query token", "/sse?token=" + secretToken, "", "", http.StatusOK},
		{"valid path token", "/mcp/" + secretToken + "/sse", "", "", http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			if tt.headerKey != "" {
				req.Header.Set(tt.headerKey, tt.headerVal)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tt.expectedStatus {
				t.Errorf("expected status %d, got %d", tt.expectedStatus, rec.Code)
			}
		})
	}
}

func TestReadOnlyTokenRBAC(t *testing.T) {
	mw := NewMiddlewareWithOptions(Options{
		AdminToken:    "admin-tok-12345",
		ReadOnlyToken: "ro-tok-67890",
	})
	var gotRole string
	handler := mw.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRole = ResolveRequestMeta(r.Header).Role
		w.WriteHeader(http.StatusOK)
	}))

	reqRO := httptest.NewRequest(http.MethodPost, "/mcp/ro-tok-67890", nil)
	recRO := httptest.NewRecorder()
	handler.ServeHTTP(recRO, reqRO)
	if recRO.Code != http.StatusOK || gotRole != RoleReadOnly {
		t.Fatalf("expected readonly role, got code=%d role=%q", recRO.Code, gotRole)
	}

	reqAdmin := httptest.NewRequest(http.MethodPost, "/mcp/admin-tok-12345", nil)
	recAdmin := httptest.NewRecorder()
	handler.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK || gotRole != RoleAdmin {
		t.Fatalf("expected admin role, got code=%d role=%q", recAdmin.Code, gotRole)
	}
}

func TestCloudflareAccessJWTModes(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{{
				"kid": "k1",
				"kty": "RSA",
				"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
			}},
		})
	}))
	defer jwks.Close()

	verifier, err := cf.NewAccessVerifier(cf.AccessConfig{
		TeamDomain: "team.cloudflareaccess.com",
		Audience:   "aud-1",
		CertsURL:   jwks.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	hdr, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	pay, _ := json.Marshal(map[string]any{
		"iss":   "https://team.cloudflareaccess.com",
		"aud":   "aud-1",
		"email": "owner@example.com",
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	unsigned := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pay)
	sum := sha256.Sum256([]byte(unsigned))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	jwt := unsigned + "." + base64.RawURLEncoding.EncodeToString(sig)

	// Optional mode: CF Access JWT alone succeeds without AUTH_TOKEN
	optMW := NewMiddlewareWithOptions(Options{
		AdminToken:     "secret-admin",
		AccessVerifier: verifier,
		AccessRequired: false,
	})
	var gotMeta RequestMeta
	optH := optMW.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMeta = ResolveRequestMeta(r.Header)
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("CF-Access-Jwt-Assertion", jwt)
	req.Header.Set("CF-Ray", "99aabbcc-WAW")
	rec := httptest.NewRecorder()
	optH.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotMeta.CFIdentity != "owner@example.com" || gotMeta.CFRay != "99aabbcc-WAW" {
		t.Fatalf("optional CF Access failed: code=%d meta=%+v", rec.Code, gotMeta)
	}

	// Required mode: token alone without JWT must be rejected
	reqMW := NewMiddlewareWithOptions(Options{
		AdminToken:     "secret-admin",
		AccessVerifier: verifier,
		AccessRequired: true,
	})
	reqH := reqMW.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	noJWT := httptest.NewRequest(http.MethodPost, "/mcp/secret-admin", nil)
	recNoJWT := httptest.NewRecorder()
	reqH.ServeHTTP(recNoJWT, noJWT)
	if recNoJWT.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when CF Access required and JWT missing, got %d", recNoJWT.Code)
	}

	both := httptest.NewRequest(http.MethodPost, "/mcp/secret-admin", nil)
	both.Header.Set("CF-Access-Jwt-Assertion", jwt)
	recBoth := httptest.NewRecorder()
	reqH.ServeHTTP(recBoth, both)
	if recBoth.Code != http.StatusOK {
		t.Fatalf("expected 200 when both JWT and token provided, got %d", recBoth.Code)
	}
}

func TestConstantTimeCompare(t *testing.T) {
	if !constantTimeCompare("abc", "abc") {
		t.Fatal("expected matching tokens to compare equal")
	}
	if constantTimeCompare("abc", "abcdef") {
		t.Fatal("expected different-length tokens to compare unequal")
	}
	if constantTimeCompare("", "") {
		t.Fatal("expected empty tokens to be rejected")
	}
}

func TestSanitizeURL(t *testing.T) {
	token := "secret123"
	rawURI := "/mcp/secret123/sse?token=secret123"
	sanitized := SanitizeURL(rawURI, token)
	if sanitized != "/mcp/[REDACTED]/sse?token=[REDACTED]" {
		t.Errorf("unexpected sanitized output: %s", sanitized)
	}
}

func TestSanitizeURLHandlesEncodedToken(t *testing.T) {
	token := "secret+value%42"
	rawURI := "/mcp/" + url.PathEscape(token) + "/sse?mode=test&token=" + url.QueryEscape(token)
	sanitized := SanitizeURL(rawURI, token)
	if strings.Contains(sanitized, token) || strings.Contains(sanitized, url.PathEscape(token)) || strings.Contains(sanitized, url.QueryEscape(token)) {
		t.Fatalf("encoded token leaked after sanitization: %s", sanitized)
	}
}

func TestCORSPreflightOptions(t *testing.T) {
	mw := NewMiddleware("test-token")
	handler := mw.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodOptions, "/mcp/random/message", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("unexpected OPTIONS response: %d", rec.Code)
	}
}

func TestProxyBufferingDisabledHeaders(t *testing.T) {
	mw := NewMiddleware("test-token")
	handler := mw.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Header().Get("X-Accel-Buffering") != "no" || rec.Header().Get("Cache-Control") != "no-cache, no-transform" {
		t.Fatalf("missing buffering headers")
	}
}

func TestCanonicalClientIdentityRejectsSpoofedProxyHeadersFromPublicPeer(t *testing.T) {
	mw := NewMiddleware("test-token")
	var meta RequestMeta
	handler := mw.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		meta = ResolveRequestMeta(r.Header)
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/sse", nil)
	req.RemoteAddr = "203.0.113.55:4567"
	req.Header.Set("Authorization", "Bearer test-token")
	req.Header.Set("CF-Connecting-IP", "1.2.3.4")
	req.Header.Set("CF-Ray", "spoofed")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if meta.ClientIP != "203.0.113.55" || meta.Country != "DIRECT" || meta.CFRay != "" {
		t.Fatalf("spoofed proxy headers were trusted: %+v", meta)
	}
}
