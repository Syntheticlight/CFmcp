package cf

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultCertsTTL       = time.Hour
	defaultRefreshBackoff = 30 * time.Second
	defaultClockSkew      = 60 * time.Second
)

// AccessClaims holds the verified identity fields extracted from a Cloudflare Access JWT.
type AccessClaims struct {
	Email     string    `json:"email"`
	Sub       string    `json:"sub"`
	Issuer    string    `json:"iss"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Identity returns email if present, otherwise subject.
func (c *AccessClaims) Identity() string {
	if c == nil {
		return ""
	}
	if strings.TrimSpace(c.Email) != "" {
		return strings.TrimSpace(c.Email)
	}
	return strings.TrimSpace(c.Sub)
}

// AccessVerifier verifies Cloudflare Access JWS assertions (CF-Access-Jwt-Assertion
// header or CF_Authorization cookie) using only the Go standard library.
type AccessVerifier struct {
	teamDomain string
	issuer     string
	audience   string
	certsURL   string
	httpClient *http.Client
	now        func() time.Time

	mu          sync.RWMutex
	keys        map[string]crypto.PublicKey
	fetchedAt   time.Time
	lastAttempt time.Time
}

// AccessConfig configures a Cloudflare Access JWT verifier.
type AccessConfig struct {
	TeamDomain string
	Audience   string
	CertsURL   string
	HTTPClient *http.Client
}

// NewAccessVerifier constructs a verifier for a Cloudflare Access application.
func NewAccessVerifier(cfg AccessConfig) (*AccessVerifier, error) {
	domain := normalizeTeamDomain(cfg.TeamDomain)
	if domain == "" {
		return nil, errors.New("CF_ACCESS_TEAM_DOMAIN is required")
	}
	aud := strings.TrimSpace(cfg.Audience)
	if aud == "" {
		return nil, errors.New("CF_ACCESS_AUD is required")
	}
	certsURL := strings.TrimSpace(cfg.CertsURL)
	if certsURL == "" {
		certsURL = "https://" + domain + "/cdn-cgi/access/certs"
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return &AccessVerifier{
		teamDomain: domain,
		issuer:     "https://" + domain,
		audience:   aud,
		certsURL:   certsURL,
		httpClient: client,
		now:        time.Now,
		keys:       make(map[string]crypto.PublicKey),
	}, nil
}

// TeamDomain returns the normalized Cloudflare Access team domain.
func (v *AccessVerifier) TeamDomain() string {
	if v == nil {
		return ""
	}
	return v.teamDomain
}

func normalizeTeamDomain(raw string) string {
	d := strings.TrimSpace(raw)
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	d = strings.TrimRight(d, "/")
	if idx := strings.Index(d, "/"); idx != -1 {
		d = d[:idx]
	}
	return strings.ToLower(strings.TrimSpace(d))
}

// ExtractAccessToken pulls the Cloudflare Access JWT from the standard header
// or fallback cookie.
func ExtractAccessToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	if hdr := strings.TrimSpace(r.Header.Get("CF-Access-Jwt-Assertion")); hdr != "" {
		return hdr
	}
	if c, err := r.Cookie("CF_Authorization"); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

type jwsHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Typ string `json:"typ"`
}

type jwtClaimsPayload struct {
	Iss   string          `json:"iss"`
	Aud   json.RawMessage `json:"aud"`
	Sub   string          `json:"sub"`
	Email string          `json:"email"`
	Exp   int64           `json:"exp"`
	Nbf   int64           `json:"nbf"`
}

// VerifyRequest extracts and verifies the Cloudflare Access JWT from r.
func (v *AccessVerifier) VerifyRequest(r *http.Request) (*AccessClaims, error) {
	token := ExtractAccessToken(r)
	if token == "" {
		return nil, errors.New("missing Cloudflare Access JWT")
	}
	return v.VerifyToken(r.Context(), token)
}

// VerifyToken validates a compact JWS string against the cached/remote JWKS.
func (v *AccessVerifier) VerifyToken(ctx context.Context, rawToken string) (*AccessClaims, error) {
	if v == nil {
		return nil, errors.New("access verifier not configured")
	}
	parts := strings.Split(strings.TrimSpace(rawToken), ".")
	if len(parts) != 3 {
		return nil, errors.New("invalid JWT format")
	}

	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, errors.New("invalid JWT header encoding")
	}
	var hdr jwsHeader
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return nil, errors.New("invalid JWT header JSON")
	}
	if hdr.Alg == "" || strings.EqualFold(hdr.Alg, "none") {
		return nil, errors.New("unsigned or missing JWT algorithm rejected")
	}
	if !isSupportedAlg(hdr.Alg) {
		return nil, fmt.Errorf("unsupported JWT algorithm %q", hdr.Alg)
	}
	if hdr.Kid == "" {
		return nil, errors.New("JWT missing key id (kid)")
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errors.New("invalid JWT payload encoding")
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("invalid JWT signature encoding")
	}

	pubKey, err := v.getKey(ctx, hdr.Kid)
	if err != nil {
		return nil, err
	}

	signingInput := parts[0] + "." + parts[1]
	if err := verifySignature(hdr.Alg, pubKey, []byte(signingInput), sigBytes); err != nil {
		return nil, err
	}

	var payload jwtClaimsPayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return nil, errors.New("invalid JWT payload JSON")
	}

	if strings.TrimRight(payload.Iss, "/") != v.issuer {
		return nil, fmt.Errorf("invalid JWT issuer %q", payload.Iss)
	}
	if !audienceMatches(payload.Aud, v.audience) {
		return nil, errors.New("JWT audience mismatch")
	}

	now := v.now()
	if payload.Exp <= 0 || now.After(time.Unix(payload.Exp, 0).Add(defaultClockSkew)) {
		return nil, errors.New("JWT expired")
	}
	if payload.Nbf > 0 && now.Before(time.Unix(payload.Nbf, 0).Add(-defaultClockSkew)) {
		return nil, errors.New("JWT not yet valid")
	}

	return &AccessClaims{
		Email:     strings.TrimSpace(payload.Email),
		Sub:       strings.TrimSpace(payload.Sub),
		Issuer:    payload.Iss,
		ExpiresAt: time.Unix(payload.Exp, 0).UTC(),
	}, nil
}

func isSupportedAlg(alg string) bool {
	switch alg {
	case "RS256", "RS384", "RS512", "ES256", "ES384", "ES512":
		return true
	default:
		return false
	}
}

func hashForAlg(alg string) (crypto.Hash, func() hash.Hash, error) {
	switch alg {
	case "RS256", "ES256":
		return crypto.SHA256, sha256.New, nil
	case "RS384", "ES384":
		return crypto.SHA384, sha512.New384, nil
	case "RS512", "ES512":
		return crypto.SHA512, sha512.New, nil
	default:
		return 0, nil, fmt.Errorf("unsupported alg %q", alg)
	}
}

func verifySignature(alg string, key crypto.PublicKey, input, sig []byte) error {
	ch, newHash, err := hashForAlg(alg)
	if err != nil {
		return err
	}
	h := newHash()
	h.Write(input)
	digest := h.Sum(nil)

	if strings.HasPrefix(alg, "RS") {
		rsaKey, ok := key.(*rsa.PublicKey)
		if !ok {
			return errors.New("JWT algorithm/key type mismatch (expected RSA)")
		}
		if err := rsa.VerifyPKCS1v15(rsaKey, ch, digest, sig); err != nil {
			return errors.New("invalid RSA JWT signature")
		}
		return nil
	}

	ecKey, ok := key.(*ecdsa.PublicKey)
	if !ok {
		return errors.New("JWT algorithm/key type mismatch (expected ECDSA)")
	}
	partLen := (ecKey.Curve.Params().BitSize + 7) / 8
	if len(sig) != 2*partLen {
		return errors.New("invalid ECDSA JWT signature length")
	}
	r := new(big.Int).SetBytes(sig[:partLen])
	s := new(big.Int).SetBytes(sig[partLen:])
	if !ecdsa.Verify(ecKey, digest, r, s) {
		return errors.New("invalid ECDSA JWT signature")
	}
	return nil
}

func audienceMatches(raw json.RawMessage, expected string) bool {
	if len(raw) == 0 {
		return false
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return single == expected
	}
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		for _, item := range list {
			if item == expected {
				return true
			}
		}
	}
	return false
}

type jwksDocument struct {
	Keys []jwkEntry `json:"keys"`
}

type jwkEntry struct {
	Kid string `json:"kid"`
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	N   string `json:"n"`
	E   string `json:"e"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (v *AccessVerifier) getKey(ctx context.Context, kid string) (crypto.PublicKey, error) {
	now := v.now()

	v.mu.RLock()
	key, found := v.keys[kid]
	fresh := !v.fetchedAt.IsZero() && now.Sub(v.fetchedAt) < defaultCertsTTL
	v.mu.RUnlock()
	if found && fresh {
		return key, nil
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	// Re-check under write lock.
	if k, ok := v.keys[kid]; ok && !v.fetchedAt.IsZero() && now.Sub(v.fetchedAt) < defaultCertsTTL {
		return k, nil
	}

	// Rate-limit refreshes on unknown kids while still allowing immediate fetch
	// on first load or when cache expired.
	cacheExpired := v.fetchedAt.IsZero() || now.Sub(v.fetchedAt) >= defaultCertsTTL
	if !cacheExpired && !v.lastAttempt.IsZero() && now.Sub(v.lastAttempt) < defaultRefreshBackoff {
		if k, ok := v.keys[kid]; ok {
			return k, nil
		}
		return nil, fmt.Errorf("unknown JWT key id %q", kid)
	}

	v.lastAttempt = now
	keys, err := v.fetchJWKS(ctx)
	if err != nil {
		if k, ok := v.keys[kid]; ok {
			return k, nil
		}
		return nil, err
	}
	v.keys = keys
	v.fetchedAt = now

	k, ok := v.keys[kid]
	if !ok {
		return nil, fmt.Errorf("unknown JWT key id %q", kid)
	}
	return k, nil
}

func (v *AccessVerifier) fetchJWKS(ctx context.Context) (map[string]crypto.PublicKey, error) {
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, v.certsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build JWKS request: %w", err)
	}
	resp, err := v.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch Cloudflare Access certs: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch Cloudflare Access certs returned HTTP %d", resp.StatusCode)
	}

	var doc jwksDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode Cloudflare Access JWKS: %w", err)
	}

	parsed := make(map[string]crypto.PublicKey, len(doc.Keys))
	for _, entry := range doc.Keys {
		if entry.Kid == "" {
			continue
		}
		pub, err := parseJWK(entry)
		if err != nil {
			continue
		}
		parsed[entry.Kid] = pub
	}
	if len(parsed) == 0 {
		return nil, errors.New("no usable keys found in Cloudflare Access JWKS")
	}
	return parsed, nil
}

func parseJWK(j jwkEntry) (crypto.PublicKey, error) {
	switch j.Kty {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(j.N)
		if err != nil || len(nBytes) == 0 {
			return nil, errors.New("invalid RSA modulus")
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(j.E)
		if err != nil || len(eBytes) == 0 {
			return nil, errors.New("invalid RSA exponent")
		}
		e := 0
		for _, b := range eBytes {
			e = (e << 8) | int(b)
		}
		if e <= 1 {
			return nil, errors.New("invalid RSA exponent value")
		}
		return &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: e,
		}, nil
	case "EC":
		var curve elliptic.Curve
		switch j.Crv {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, fmt.Errorf("unsupported EC curve %q", j.Crv)
		}
		xBytes, err := base64.RawURLEncoding.DecodeString(j.X)
		if err != nil {
			return nil, errors.New("invalid EC X coordinate")
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(j.Y)
		if err != nil {
			return nil, errors.New("invalid EC Y coordinate")
		}
		x := new(big.Int).SetBytes(xBytes)
		y := new(big.Int).SetBytes(yBytes)
		if !curve.IsOnCurve(x, y) {
			return nil, errors.New("EC public key point not on curve")
		}
		return &ecdsa.PublicKey{Curve: curve, X: x, Y: y}, nil
	default:
		return nil, fmt.Errorf("unsupported JWK kty %q", j.Kty)
	}
}
