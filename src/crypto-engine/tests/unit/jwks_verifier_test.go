package unit_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"quicksign/crypto-engine/internal/adapters/outbound/sso_jwks"
	"quicksign/crypto-engine/internal/core/domain"
)

type mockJwksProvider struct {
	mu           sync.RWMutex
	keys         []map[string]any
	jwksHits     atomic.Int32
	failJwks     atomic.Bool
	server       *httptest.Server
}

func newMockJwksProvider(t *testing.T) *mockJwksProvider {
	t.Helper()
	p := &mockJwksProvider{}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":   p.server.URL,
			"jwks_uri": p.server.URL + "/.well-known/jwks",
		})
	})
	mux.HandleFunc("/.well-known/jwks", func(w http.ResponseWriter, r *http.Request) {
		p.jwksHits.Add(1)
		if p.failJwks.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		p.mu.RLock()
		keysCopy := append([]map[string]any(nil), p.keys...)
		p.mu.RUnlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": keysCopy,
		})
	})

	p.server = httptest.NewServer(mux)
	t.Cleanup(p.server.Close)
	return p
}

func (p *mockJwksProvider) setKeys(keys ...map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.keys = keys
}

func rsaPublicKeyToJwk(kid string, pub *rsa.PublicKey) map[string]any {
	return map[string]any{
		"kty": "RSA",
		"use": "sig",
		"alg": "RS256",
		"kid": kid,
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
	}
}

func ecdsaPublicKeyToJwk(kid string, pub *ecdsa.PublicKey) map[string]any {
	byteLen := (pub.Curve.Params().BitSize + 7) / 8
	xBytes := make([]byte, byteLen)
	yBytes := make([]byte, byteLen)
	pub.X.FillBytes(xBytes)
	pub.Y.FillBytes(yBytes)
	return map[string]any{
		"kty": "EC",
		"use": "sig",
		"alg": "ES256",
		"crv": "P-256",
		"kid": kid,
		"x":   base64.RawURLEncoding.EncodeToString(xBytes),
		"y":   base64.RawURLEncoding.EncodeToString(yBytes),
	}
}

func signRsaJwt(t *testing.T, priv *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	if kid != "" {
		tok.Header["kid"] = kid
	}
	signed, err := tok.SignedString(priv)
	require.NoError(t, err)
	return signed
}

func TestJwksJwtVerifier_ValidRSA2048AndECDSAP256_WithSingleAndArrayRoles(t *testing.T) {
	provider := newMockJwksProvider(t)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	provider.setKeys(
		rsaPublicKeyToJwk("rsa-kid-1", &rsaKey.PublicKey),
		ecdsaPublicKeyToJwk("ec-kid-1", &ecKey.PublicKey),
	)

	verifier, err := sso_jwks.NewJwksJwtVerifier(sso_jwks.JwksVerifierConfig{
		Authority:  provider.server.URL,
		HTTPClient: provider.server.Client(),
	})
	require.NoError(t, err)
	require.NoError(t, verifier.WarmUp(context.Background()))

	// 1. Valid RSA-2048 token with trailing slash issuer + single string role
	rsaToken := signRsaJwt(t, rsaKey, "rsa-kid-1", jwt.MapClaims{
		"iss":  provider.server.URL + "/",
		"sub":  "user-rsa-01",
		"role": "admin",
		"exp":  time.Now().Add(15 * time.Minute).Unix(),
	})
	claims, err := verifier.VerifyAccessToken(context.Background(), rsaToken)
	require.NoError(t, err)
	assert.Equal(t, "user-rsa-01", claims.Subject)
	assert.Equal(t, domain.FlexibleRoleClaim{"admin"}, claims.Roles)

	// 2. Valid ECDSA-P256 token with array roles
	ecTok := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss":  provider.server.URL,
		"sub":  "user-ec-02",
		"role": []string{"user", "sso-admin"},
		"exp":  time.Now().Add(15 * time.Minute).Unix(),
	})
	ecTok.Header["kid"] = "ec-kid-1"
	ecSigned, err := ecTok.SignedString(ecKey)
	require.NoError(t, err)

	ecClaims, err := verifier.VerifyAccessToken(context.Background(), ecSigned)
	require.NoError(t, err)
	assert.Equal(t, "user-ec-02", ecClaims.Subject)
	assert.Equal(t, domain.FlexibleRoleClaim{"user", "sso-admin"}, ecClaims.Roles)

	// Confirm both verifications hit in-memory cache with only 1 initial JWKS fetch
	assert.Equal(t, int32(1), provider.jwksHits.Load())
}

func TestJwksJwtVerifier_RejectsTamperedForgedAlgNoneAndHS256(t *testing.T) {
	provider := newMockJwksProvider(t)

	trustedKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	attackerKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	provider.setKeys(rsaPublicKeyToJwk("kid-trusted", &trustedKey.PublicKey))

	verifier, err := sso_jwks.NewJwksJwtVerifier(sso_jwks.JwksVerifierConfig{
		Authority:  provider.server.URL,
		HTTPClient: provider.server.Client(),
	})
	require.NoError(t, err)
	require.NoError(t, verifier.WarmUp(context.Background()))

	// 1. Token signed by attacker's RSA key claiming trusted kid
	forged := signRsaJwt(t, attackerKey, "kid-trusted", jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "victim-user",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	_, err = verifier.VerifyAccessToken(context.Background(), forged)
	assert.ErrorIs(t, err, domain.ErrTokenInvalid)

	// 2. Valid token with tampered payload ("sub" replaced after signing)
	validToken := signRsaJwt(t, trustedKey, "kid-trusted", jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "normal-user",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	parts := strings.Split(validToken, ".")
	fakePayload := base64.RawURLEncoding.EncodeToString([]byte(`{"iss":"` + provider.server.URL + `","sub":"victim-admin","exp":4102444800}`))
	tampered := parts[0] + "." + fakePayload + "." + parts[2]
	_, err = verifier.VerifyAccessToken(context.Background(), tampered)
	assert.ErrorIs(t, err, domain.ErrTokenInvalid)

	// 3. alg: none bypass attempt
	noneTok := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "victim-admin",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	noneStr, err := noneTok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	require.NoError(t, err)
	_, err = verifier.VerifyAccessToken(context.Background(), noneStr)
	assert.ErrorIs(t, err, domain.ErrTokenInvalid)

	// 4. HS256 algorithm confusion attempt
	hsTok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "victim-admin",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	hsTok.Header["kid"] = "kid-trusted"
	hsStr, err := hsTok.SignedString([]byte("attacker-hmac-secret"))
	require.NoError(t, err)
	_, err = verifier.VerifyAccessToken(context.Background(), hsStr)
	assert.ErrorIs(t, err, domain.ErrTokenInvalid)

	// 5. Wrong issuer
	wrongIss := signRsaJwt(t, trustedKey, "kid-trusted", jwt.MapClaims{
		"iss": "https://evil-idp.example.com",
		"sub": "user-01",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	_, err = verifier.VerifyAccessToken(context.Background(), wrongIss)
	assert.ErrorIs(t, err, domain.ErrTokenInvalid)

	// 6. Missing exp claim
	noExp := signRsaJwt(t, trustedKey, "kid-trusted", jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "user-01",
	})
	_, err = verifier.VerifyAccessToken(context.Background(), noExp)
	assert.ErrorIs(t, err, domain.ErrTokenInvalid)
}

func TestJwksJwtVerifier_ClockSkewLeewayAndExpiration(t *testing.T) {
	provider := newMockJwksProvider(t)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	provider.setKeys(rsaPublicKeyToJwk("kid-exp", &rsaKey.PublicKey))

	verifier, err := sso_jwks.NewJwksJwtVerifier(sso_jwks.JwksVerifierConfig{
		Authority:       provider.server.URL,
		ClockSkewLeeway: 5 * time.Minute,
		HTTPClient:      provider.server.Client(),
	})
	require.NoError(t, err)

	// Expired 2 minutes ago (within 5-minute leeway) -> accepted
	withinLeeway := signRsaJwt(t, rsaKey, "kid-exp", jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "user-leeway",
		"exp": time.Now().Add(-2 * time.Minute).Unix(),
	})
	claims, err := verifier.VerifyAccessToken(context.Background(), withinLeeway)
	require.NoError(t, err)
	assert.Equal(t, "user-leeway", claims.Subject)

	// Expired 10 minutes ago (beyond 5-minute leeway) -> ErrTokenExpired
	expired := signRsaJwt(t, rsaKey, "kid-exp", jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "user-expired",
		"exp": time.Now().Add(-10 * time.Minute).Unix(),
	})
	_, err = verifier.VerifyAccessToken(context.Background(), expired)
	assert.ErrorIs(t, err, domain.ErrTokenExpired)
}

func TestJwksJwtVerifier_KeyRotationAndAntiDosCooldown(t *testing.T) {
	provider := newMockJwksProvider(t)
	key1, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	key2, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	provider.setKeys(rsaPublicKeyToJwk("kid-1", &key1.PublicKey))

	verifier, err := sso_jwks.NewJwksJwtVerifier(sso_jwks.JwksVerifierConfig{
		Authority:          provider.server.URL,
		MinRefreshInterval: 50 * time.Millisecond,
		HTTPClient:         provider.server.Client(),
	})
	require.NoError(t, err)
	require.NoError(t, verifier.WarmUp(context.Background()))
	assert.Equal(t, int32(1), provider.jwksHits.Load())

	// Spam 5 unknown kids within the 50ms cooldown window -> zero extra HTTP hits
	for i := 0; i < 5; i++ {
		badTok := signRsaJwt(t, key2, "unknown-kid-spam", jwt.MapClaims{
			"iss": provider.server.URL,
			"sub": "attacker",
			"exp": time.Now().Add(10 * time.Minute).Unix(),
		})
		_, err = verifier.VerifyAccessToken(context.Background(), badTok)
		assert.ErrorIs(t, err, domain.ErrTokenInvalid)
	}
	assert.Equal(t, int32(1), provider.jwksHits.Load(), "unknown kid spam inside cooldown must not hit JWKS endpoint")

	// Rotate SSO to key2 and wait past cooldown
	provider.setKeys(rsaPublicKeyToJwk("kid-2", &key2.PublicKey))
	time.Sleep(60 * time.Millisecond)

	rotatedToken := signRsaJwt(t, key2, "kid-2", jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "user-after-rotation",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	claims, err := verifier.VerifyAccessToken(context.Background(), rotatedToken)
	require.NoError(t, err)
	assert.Equal(t, "user-after-rotation", claims.Subject)
	assert.Equal(t, int32(2), provider.jwksHits.Load())
}

func TestJwksJwtVerifier_SsoUnavailable_FailsClosed(t *testing.T) {
	provider := newMockJwksProvider(t)
	provider.failJwks.Store(true)

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	verifier, err := sso_jwks.NewJwksJwtVerifier(sso_jwks.JwksVerifierConfig{
		Authority:  provider.server.URL,
		HTTPClient: provider.server.Client(),
	})
	require.NoError(t, err)

	token := signRsaJwt(t, rsaKey, "kid-1", jwt.MapClaims{
		"iss": provider.server.URL,
		"sub": "user-01",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	_, err = verifier.VerifyAccessToken(context.Background(), token)
	assert.ErrorIs(t, err, domain.ErrJwksUnavailable)
}

func TestJwksJwtVerifier_UpgradesHttpJwksUriBehindHttpsProxy(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	jwkDoc := map[string]any{
		"keys": []map[string]any{rsaPublicKeyToJwk("kid-proxy", &rsaKey.PublicKey)},
	}

	var tlsServer *httptest.Server
	tlsServer = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			// Simulate reverse proxy without X-Forwarded-Proto: discovery advertises http:// on the same host
			httpURI := strings.Replace(tlsServer.URL, "https://", "http://", 1) + "/.well-known/jwks"
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":   tlsServer.URL,
				"jwks_uri": httpURI,
			})
		case "/.well-known/jwks":
			_ = json.NewEncoder(w).Encode(jwkDoc)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tlsServer.Close()

	verifier, err := sso_jwks.NewJwksJwtVerifier(sso_jwks.JwksVerifierConfig{
		Authority:  tlsServer.URL,
		HTTPClient: tlsServer.Client(),
	})
	require.NoError(t, err)
	require.NoError(t, verifier.WarmUp(context.Background()))

	token := signRsaJwt(t, rsaKey, "kid-proxy", jwt.MapClaims{
		"iss": tlsServer.URL,
		"sub": "proxy-user",
		"exp": time.Now().Add(10 * time.Minute).Unix(),
	})
	claims, err := verifier.VerifyAccessToken(context.Background(), token)
	require.NoError(t, err)
	assert.Equal(t, "proxy-user", claims.Subject)
}
