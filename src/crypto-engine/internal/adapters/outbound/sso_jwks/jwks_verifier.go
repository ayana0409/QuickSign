package sso_jwks

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
)

const (
	defaultCacheTTL           = 1 * time.Hour
	defaultMinRefreshInterval = 30 * time.Second
	defaultHTTPTimeout        = 5 * time.Second
	defaultClockSkewLeeway    = 5 * time.Minute
	maxDiscoveryBodyBytes     = 1 << 20 // 1 MB safety cap for OIDC/JWKS JSON payloads
)

// allowedSigningMethods restricts verification exclusively to asymmetric RSA and ECDSA algorithms.
// Symmetric HMAC (HS*) and "none" are strictly rejected to prevent algorithm confusion attacks.
var allowedSigningMethods = []string{
	jwt.SigningMethodRS256.Alg(),
	jwt.SigningMethodRS384.Alg(),
	jwt.SigningMethodRS512.Alg(),
	jwt.SigningMethodES256.Alg(),
	jwt.SigningMethodES384.Alg(),
	jwt.SigningMethodES512.Alg(),
}

// JwksVerifierConfig configures the SSO OIDC/JWKS verifier.
type JwksVerifierConfig struct {
	Authority          string
	CacheTTL           time.Duration
	MinRefreshInterval time.Duration
	HTTPTimeout        time.Duration
	ClockSkewLeeway    time.Duration
	InsecureSkipVerify bool
	HTTPClient         *http.Client
}

// JwksJwtVerifier implements ports.JwtVerifierPort using OIDC Discovery + cached JWKS public keys.
type JwksJwtVerifier struct {
	authority          string
	validIssuers       []string
	cacheTTL           time.Duration
	minRefreshInterval time.Duration
	clockSkewLeeway    time.Duration
	httpClient         *http.Client

	mu          sync.RWMutex
	keysByKid   map[string]crypto.PublicKey
	allKeys     []crypto.PublicKey
	jwksURI     string
	fetchedAt   time.Time
	lastAttempt time.Time

	refreshMu sync.Mutex
}

// NewJwksJwtVerifier constructs a thread-safe JWKS JWT verifier for the specified OIDC authority.
func NewJwksJwtVerifier(cfg JwksVerifierConfig) (*JwksJwtVerifier, error) {
	authority := strings.TrimRight(strings.TrimSpace(cfg.Authority), "/")
	if authority == "" {
		return nil, errors.New("SSO authority cannot be empty")
	}

	cacheTTL := cfg.CacheTTL
	if cacheTTL <= 0 {
		cacheTTL = defaultCacheTTL
	}

	minRefresh := cfg.MinRefreshInterval
	if minRefresh <= 0 {
		minRefresh = defaultMinRefreshInterval
	}

	timeout := cfg.HTTPTimeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}

	leeway := cfg.ClockSkewLeeway
	if leeway < 0 {
		leeway = 0
	} else if leeway == 0 {
		leeway = defaultClockSkewLeeway
	}

	client := cfg.HTTPClient
	if client == nil {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		if cfg.InsecureSkipVerify {
			transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- explicit opt-in for local self-signed dev SSO
		}
		client = &http.Client{
			Timeout:   timeout,
			Transport: transport,
		}
	}

	return &JwksJwtVerifier{
		authority:          authority,
		validIssuers:       []string{authority, authority + "/"},
		cacheTTL:           cacheTTL,
		minRefreshInterval: minRefresh,
		clockSkewLeeway:    leeway,
		httpClient:         client,
		keysByKid:          make(map[string]crypto.PublicKey),
	}, nil
}

// WarmUp pre-fetches OIDC discovery metadata and JWKS keys so the first request validates locally in RAM.
func (v *JwksJwtVerifier) WarmUp(ctx context.Context) error {
	return v.refreshKeys(ctx, true)
}

// VerifyAccessToken cryptographically verifies the JWT signature, issuer, expiration, and subject.
func (v *JwksJwtVerifier) VerifyAccessToken(ctx context.Context, tokenStr string) (*domain.JwtUserClaims, error) {
	trimmed := strings.TrimSpace(tokenStr)
	if trimmed == "" {
		return nil, domain.ErrTokenInvalid
	}

	var jwksUnavailableErr error
	claims := jwt.MapClaims{}

	parser := jwt.NewParser(
		jwt.WithValidMethods(allowedSigningMethods),
		jwt.WithExpirationRequired(),
		jwt.WithLeeway(v.clockSkewLeeway),
	)

	token, err := parser.ParseWithClaims(trimmed, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		key, lookupErr := v.resolveVerificationKey(ctx, strings.TrimSpace(kid))
		if lookupErr != nil {
			if errors.Is(lookupErr, domain.ErrJwksUnavailable) {
				jwksUnavailableErr = lookupErr
			}
			return nil, lookupErr
		}
		return key, nil
	})

	if jwksUnavailableErr != nil {
		return nil, domain.ErrJwksUnavailable
	}
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, domain.ErrTokenExpired
		}
		return nil, fmt.Errorf("%w: %v", domain.ErrTokenInvalid, err)
	}
	if token == nil || !token.Valid {
		return nil, domain.ErrTokenInvalid
	}

	// Validate issuer strictly against normalized authority (with or without trailing slash, matching .NET ValidIssuers)
	iss, _ := claims.GetIssuer()
	if !v.isValidIssuer(iss) {
		return nil, fmt.Errorf("%w: untrusted issuer '%s'", domain.ErrTokenInvalid, iss)
	}

	subject := extractSubjectClaim(claims)
	if subject == "" {
		return nil, fmt.Errorf("%w: missing subject claim", domain.ErrTokenInvalid)
	}

	roles := extractRolesClaim(claims)
	return &domain.JwtUserClaims{
		Subject: subject,
		Roles:   roles,
	}, nil
}

func (v *JwksJwtVerifier) isValidIssuer(iss string) bool {
	trimmed := strings.TrimSpace(iss)
	for _, allowed := range v.validIssuers {
		if trimmed == allowed {
			return true
		}
	}
	return false
}

func (v *JwksJwtVerifier) resolveVerificationKey(ctx context.Context, kid string) (crypto.PublicKey, error) {
	// Fast path: check in-memory cache under read lock
	if key, ok, stale := v.lookupCachedKey(kid); ok && !stale {
		return key, nil
	}

	// Slow path: refresh JWKS (rate-limited to protect SSO from unknown-kid DoS)
	refreshErr := v.refreshKeys(ctx, false)

	// Re-check cache after refresh attempt (may still serve unexpired cached key on transient refresh failure)
	if key, ok, _ := v.lookupCachedKey(kid); ok {
		return key, nil
	}

	v.mu.RLock()
	hasAnyKeys := len(v.allKeys) > 0
	v.mu.RUnlock()

	if !hasAnyKeys && refreshErr != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrJwksUnavailable, refreshErr)
	}

	return nil, fmt.Errorf("%w: signing key '%s' not found in JWKS", domain.ErrTokenInvalid, kid)
}

func (v *JwksJwtVerifier) lookupCachedKey(kid string) (crypto.PublicKey, bool, bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	if len(v.allKeys) == 0 {
		return nil, false, true
	}

	stale := time.Since(v.fetchedAt) >= v.cacheTTL

	if kid != "" {
		key, ok := v.keysByKid[kid]
		return key, ok, stale
	}

	// If token omits kid and JWKS contains a single signing key, allow matching that unique key.
	if len(v.allKeys) == 1 {
		return v.allKeys[0], true, stale
	}

	return nil, false, stale
}

func (v *JwksJwtVerifier) refreshKeys(ctx context.Context, force bool) error {
	v.refreshMu.Lock()
	defer v.refreshMu.Unlock()

	v.mu.RLock()
	lastAttempt := v.lastAttempt
	hasKeys := len(v.allKeys) > 0
	isFresh := hasKeys && time.Since(v.fetchedAt) < v.cacheTTL
	cachedJwksURI := v.jwksURI
	v.mu.RUnlock()

	// Cooldown prevents DoS amplification from repeated unknown-kid requests.
	if !force && !lastAttempt.IsZero() && time.Since(lastAttempt) < v.minRefreshInterval {
		if hasKeys {
			return nil
		}
		if isFresh {
			return nil
		}
		return errors.New("jwks refresh rate-limited after recent failure")
	}

	v.mu.Lock()
	v.lastAttempt = time.Now()
	v.mu.Unlock()

	jwksURI := cachedJwksURI
	if jwksURI == "" {
		discovered, err := v.discoverJwksURI(ctx)
		if err != nil {
			// Fallback to conventional OpenIddict JWKS path if discovery fails with non-network error
			jwksURI = v.authority + "/.well-known/jwks"
		} else {
			jwksURI = discovered
		}
	}

	keysByKid, allKeys, err := v.fetchJwks(ctx, jwksURI)
	if err != nil {
		// Retry discovery once in case jwks_uri changed at the provider
		if cachedJwksURI != "" {
			if rediscovered, discErr := v.discoverJwksURI(ctx); discErr == nil && rediscovered != "" && rediscovered != jwksURI {
				if retryMap, retryAll, retryErr := v.fetchJwks(ctx, rediscovered); retryErr == nil {
					keysByKid, allKeys, jwksURI, err = retryMap, retryAll, rediscovered, nil
				}
			}
		}
		if err != nil {
			return err
		}
	}

	if len(allKeys) == 0 {
		return errors.New("jwks endpoint returned zero usable signing keys")
	}

	v.mu.Lock()
	v.keysByKid = keysByKid
	v.allKeys = allKeys
	v.jwksURI = jwksURI
	v.fetchedAt = time.Now()
	v.mu.Unlock()

	return nil
}

type oidcDiscoveryDocument struct {
	JwksURI string `json:"jwks_uri"`
}

func (v *JwksJwtVerifier) discoverJwksURI(ctx context.Context) (string, error) {
	discoveryURL := v.authority + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("oidc discovery returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDiscoveryBodyBytes))
	if err != nil {
		return "", err
	}

	var doc oidcDiscoveryDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", err
	}

	jwksURI := strings.TrimSpace(doc.JwksURI)
	if jwksURI == "" {
		return "", errors.New("oidc discovery document missing jwks_uri")
	}

	return upgradeJwksURISchemeIfSameHost(v.authority, jwksURI), nil
}

// upgradeJwksURISchemeIfSameHost upgrades an http:// jwks_uri to https:// when the configured
// OIDC authority uses https:// and shares the same host (common behind TLS-terminating proxies).
func upgradeJwksURISchemeIfSameHost(authority, jwksURI string) string {
	authURL, err := url.Parse(authority)
	if err != nil || !strings.EqualFold(authURL.Scheme, "https") {
		return jwksURI
	}

	jwksURL, err := url.Parse(jwksURI)
	if err != nil || !strings.EqualFold(jwksURL.Scheme, "http") {
		return jwksURI
	}

	if strings.EqualFold(authURL.Host, jwksURL.Host) {
		jwksURL.Scheme = "https"
		return jwksURL.String()
	}

	return jwksURI
}

type jwkSetDocument struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Use string `json:"use"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	// RSA parameters
	N string `json:"n"`
	E string `json:"e"`
	// ECDSA parameters
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (v *JwksJwtVerifier) fetchJwks(ctx context.Context, jwksURI string) (map[string]crypto.PublicKey, []crypto.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("jwks endpoint returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDiscoveryBodyBytes))
	if err != nil {
		return nil, nil, err
	}

	var jwks jwkSetDocument
	if err := json.Unmarshal(body, &jwks); err != nil {
		return nil, nil, fmt.Errorf("failed to parse jwks json from %s (status=%d, content-type=%q): %w", jwksURI, resp.StatusCode, resp.Header.Get("Content-Type"), err)
	}

	keysByKid := make(map[string]crypto.PublicKey, len(jwks.Keys))
	allKeys := make([]crypto.PublicKey, 0, len(jwks.Keys))

	for _, k := range jwks.Keys {
		// Ignore encryption-only keys (use == "enc")
		if k.Use != "" && !strings.EqualFold(k.Use, "sig") {
			continue
		}

		pubKey, parseErr := parseJwkPublicKey(k)
		if parseErr != nil {
			continue
		}

		allKeys = append(allKeys, pubKey)
		if kid := strings.TrimSpace(k.Kid); kid != "" {
			keysByKid[kid] = pubKey
		}
	}

	return keysByKid, allKeys, nil
}

func parseJwkPublicKey(k jwkKey) (crypto.PublicKey, error) {
	switch strings.ToUpper(strings.TrimSpace(k.Kty)) {
	case "RSA":
		nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil || len(nBytes) == 0 {
			return nil, errors.New("invalid RSA modulus n")
		}
		eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil || len(eBytes) == 0 {
			return nil, errors.New("invalid RSA exponent e")
		}
		eInt := new(big.Int).SetBytes(eBytes)
		if !eInt.IsInt64() || eInt.Int64() <= 1 {
			return nil, errors.New("unsupported RSA public exponent")
		}
		return &rsa.PublicKey{
			N: new(big.Int).SetBytes(nBytes),
			E: int(eInt.Int64()),
		}, nil

	case "EC":
		var curve elliptic.Curve
		switch strings.TrimSpace(k.Crv) {
		case "P-256":
			curve = elliptic.P256()
		case "P-384":
			curve = elliptic.P384()
		case "P-521":
			curve = elliptic.P521()
		default:
			return nil, fmt.Errorf("unsupported EC curve '%s'", k.Crv)
		}

		xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil || len(xBytes) == 0 {
			return nil, errors.New("invalid EC coordinate x")
		}
		yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil || len(yBytes) == 0 {
			return nil, errors.New("invalid EC coordinate y")
		}
		x := new(big.Int).SetBytes(xBytes)
		y := new(big.Int).SetBytes(yBytes)
		if !curve.IsOnCurve(x, y) {
			return nil, errors.New("EC public key point is not on curve")
		}
		return &ecdsa.PublicKey{
			Curve: curve,
			X:     x,
			Y:     y,
		}, nil

	default:
		return nil, fmt.Errorf("unsupported JWK key type '%s'", k.Kty)
	}
}

func extractSubjectClaim(claims jwt.MapClaims) string {
	if sub, ok := claims["sub"].(string); ok && strings.TrimSpace(sub) != "" {
		return strings.TrimSpace(sub)
	}
	if nameID, ok := claims["http://schemas.xmlsoap.org/ws/2005/05/identity/claims/nameidentifier"].(string); ok && strings.TrimSpace(nameID) != "" {
		return strings.TrimSpace(nameID)
	}
	return ""
}

func extractRolesClaim(claims jwt.MapClaims) domain.FlexibleRoleClaim {
	raw, exists := claims["role"]
	if !exists || raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var roles domain.FlexibleRoleClaim
	if err := json.Unmarshal(encoded, &roles); err != nil {
		return nil
	}
	return roles
}

// Compile-time check ensuring JwksJwtVerifier satisfies ports.JwtVerifierPort.
var _ ports.JwtVerifierPort = (*JwksJwtVerifier)(nil)
