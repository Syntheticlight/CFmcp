package cf

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func signRS256(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrJSON, _ := json.Marshal(map[string]any{"alg": "RS256", "kid": kid, "typ": "JWT"})
	payJSON, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(payJSON)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func signES256(t *testing.T, key *ecdsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	hdrJSON, _ := json.Marshal(map[string]any{"alg": "ES256", "kid": kid, "typ": "JWT"})
	payJSON, _ := json.Marshal(claims)
	input := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." + base64.RawURLEncoding.EncodeToString(payJSON)
	sum := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	partLen := (key.Curve.Params().BitSize + 7) / 8
	sig := make([]byte, 2*partLen)
	r.FillBytes(sig[:partLen])
	s.FillBytes(sig[partLen:])
	return input + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func rsaToJWK(kid string, pub *rsa.PublicKey) jwkEntry {
	return jwkEntry{
		Kid: kid,
		Kty: "RSA",
		N:   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		E:   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func ecToJWK(kid string, pub *ecdsa.PublicKey) jwkEntry {
	return jwkEntry{
		Kid: kid,
		Kty: "EC",
		Crv: "P-256",
		X:   base64.RawURLEncoding.EncodeToString(pub.X.Bytes()),
		Y:   base64.RawURLEncoding.EncodeToString(pub.Y.Bytes()),
	}
}

func TestAccessVerifierRSAAndECDSAAndRotation(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	var rotated atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		keys := []jwkEntry{rsaToJWK("rsa-1", &rsaKey.PublicKey)}
		if rotated.Load() {
			keys = append(keys, ecToJWK("ec-2", &ecKey.PublicKey))
		}
		_ = json.NewEncoder(w).Encode(jwksDocument{Keys: keys})
	}))
	defer srv.Close()

	verifier, err := NewAccessVerifier(AccessConfig{
		TeamDomain: "https://myteam.cloudflareaccess.com/",
		Audience:   "aud-tag-123",
		CertsURL:   srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}

	baseTime := time.Now()
	verifier.now = func() time.Time { return baseTime }

	validClaims := map[string]any{
		"iss":   "https://myteam.cloudflareaccess.com",
		"aud":   []string{"aud-tag-123"},
		"sub":   "user-1",
		"email": "alice@example.com",
		"exp":   baseTime.Add(10 * time.Minute).Unix(),
		"nbf":   baseTime.Add(-1 * time.Minute).Unix(),
	}

	tokRSA := signRS256(t, rsaKey, "rsa-1", validClaims)
	claims, err := verifier.VerifyToken(context.Background(), tokRSA)
	if err != nil || claims.Identity() != "alice@example.com" {
		t.Fatalf("expected valid RSA token, got claims=%+v err=%v", claims, err)
	}

	// Wrong audience
	badAud := map[string]any{
		"iss": "https://myteam.cloudflareaccess.com",
		"aud": "wrong-aud",
		"exp": baseTime.Add(10 * time.Minute).Unix(),
	}
	if _, err := verifier.VerifyToken(context.Background(), signRS256(t, rsaKey, "rsa-1", badAud)); err == nil {
		t.Fatal("expected wrong audience to fail")
	}

	// Wrong issuer
	badIss := map[string]any{
		"iss": "https://evil.cloudflareaccess.com",
		"aud": "aud-tag-123",
		"exp": baseTime.Add(10 * time.Minute).Unix(),
	}
	if _, err := verifier.VerifyToken(context.Background(), signRS256(t, rsaKey, "rsa-1", badIss)); err == nil {
		t.Fatal("expected wrong issuer to fail")
	}

	// Expired token
	expired := map[string]any{
		"iss": "https://myteam.cloudflareaccess.com",
		"aud": "aud-tag-123",
		"exp": baseTime.Add(-5 * time.Minute).Unix(),
	}
	if _, err := verifier.VerifyToken(context.Background(), signRS256(t, rsaKey, "rsa-1", expired)); err == nil {
		t.Fatal("expected expired token to fail")
	}

	// Tampered signature
	if _, err := verifier.VerifyToken(context.Background(), tokRSA[:len(tokRSA)-2]+"xx"); err == nil {
		t.Fatal("expected tampered token to fail")
	}

	// alg=none rejected
	noneHdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","kid":"rsa-1"}`))
	nonePay := base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"https://myteam.cloudflareaccess.com","aud":"aud-tag-123","exp":9999999999}`))
	if _, err := verifier.VerifyToken(context.Background(), noneHdr+"."+nonePay+"."); err == nil {
		t.Fatal("expected alg=none to be rejected")
	}

	// Key rotation triggers refresh after backoff
	rotated.Store(true)
	verifier.now = func() time.Time { return baseTime.Add(45 * time.Second) }
	tokEC := signES256(t, ecKey, "ec-2", validClaims)
	ecClaims, err := verifier.VerifyToken(context.Background(), tokEC)
	if err != nil || ecClaims.Identity() != "alice@example.com" {
		t.Fatalf("expected rotated ECDSA token to verify, got claims=%+v err=%v", ecClaims, err)
	}

	// Request cookie fallback
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.AddCookie(&http.Cookie{Name: "CF_Authorization", Value: tokEC})
	if got, err := verifier.VerifyRequest(req); err != nil || got.Email != "alice@example.com" {
		t.Fatalf("expected cookie fallback to verify, got %+v %v", got, err)
	}
}
