package unit_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"quicksign/crypto-engine/internal/adapters/outbound/redis"
	httpInbound "quicksign/crypto-engine/internal/adapters/inbound/http"
	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
)

type mockJwtVerifier struct {
	claims *domain.JwtUserClaims
	err    error
}

func (m *mockJwtVerifier) VerifyAccessToken(_ context.Context, _ string) (*domain.JwtUserClaims, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.claims, nil
}

func TestAuthMiddleware_ApiKey_ValidScope_Success(t *testing.T) {
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()

	apiKeySecret := "qs_live_prefix_validsecret123"
	hash := sha256.Sum256([]byte(apiKeySecret))
	hashHex := hex.EncodeToString(hash[:])

	mockRepo.ApiKeys[hashHex] = &domain.ApiKeyCacheItem{
		ID:       "key-001",
		UserID:   "user-api-01",
		Scopes:   "sign,verify",
		IsActive: true,
	}

	mw := httpInbound.NewAuthMiddleware(mockRepo, mockCache, nil)

	var reachedHandler bool
	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reachedHandler = true
		userId := r.Context().Value(httpInbound.UserIDContextKey).(string)
		assert.Equal(t, "user-api-01", userId)
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req.Header.Set("X-API-Key", apiKeySecret)
	rec := httptest.NewRecorder()

	mw.RequireAuth("sign", testHandler)(rec, req)

	assert.True(t, reachedHandler)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestAuthMiddleware_ApiKey_InsufficientScope_ReturnsForbidden(t *testing.T) {
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()

	apiKeySecret := "qs_live_prefix_verifyonly"
	hash := sha256.Sum256([]byte(apiKeySecret))
	hashHex := hex.EncodeToString(hash[:])

	mockRepo.ApiKeys[hashHex] = &domain.ApiKeyCacheItem{
		ID:       "key-002",
		UserID:   "user-verify-only",
		Scopes:   "verify", // lacks "sign"
		IsActive: true,
	}

	mw := httpInbound.NewAuthMiddleware(mockRepo, mockCache, nil)

	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not have been called")
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req.Header.Set("X-API-Key", apiKeySecret)
	rec := httptest.NewRecorder()

	mw.RequireAuth("sign", testHandler)(rec, req)

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "API_KEY_SCOPE_INSUFFICIENT")
}

func TestAuthMiddleware_NoAuthHeaders_ReturnsUnauthorized(t *testing.T) {
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()
	mw := httpInbound.NewAuthMiddleware(mockRepo, mockCache, nil)

	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not have been called")
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	rec := httptest.NewRecorder()

	mw.RequireAuth("sign", testHandler)(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), "UNAUTHORIZED")
}

func TestAuthMiddleware_BearerJwt_ValidSignature_Success(t *testing.T) {
	mw := httpInbound.NewAuthMiddleware(NewMockDocumentRepository(), NewMockAuthCacheAdapter(), &mockJwtVerifier{
		claims: &domain.JwtUserClaims{Subject: "verified-user-123"},
	})

	var gotUserID string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID, _ = r.Context().Value(httpInbound.UserIDContextKey).(string)
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req.Header.Set("Authorization", "Bearer valid.signed.jwt")
	rec := httptest.NewRecorder()

	mw.RequireAuth("sign", handler)(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "verified-user-123", gotUserID)
}

func TestAuthMiddleware_BearerJwt_Expired_ReturnsSessionExpired(t *testing.T) {
	mw := httpInbound.NewAuthMiddleware(NewMockDocumentRepository(), NewMockAuthCacheAdapter(), &mockJwtVerifier{
		err: domain.ErrTokenExpired,
	})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not have been called")
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req.Header.Set("Authorization", "Bearer expired.jwt")
	rec := httptest.NewRecorder()

	mw.RequireAuth("sign", handler)(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), "SESSION_EXPIRED")
}

func TestAuthMiddleware_BearerJwt_InvalidOrNilVerifier_FailsClosed(t *testing.T) {
	// 1. Invalid / tampered JWT -> 401 UNAUTHORIZED
	mwInvalid := httpInbound.NewAuthMiddleware(NewMockDocumentRepository(), NewMockAuthCacheAdapter(), &mockJwtVerifier{
		err: domain.ErrTokenInvalid,
	})
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req1.Header.Set("Authorization", "Bearer forged.jwt")
	rec1 := httptest.NewRecorder()
	mwInvalid.RequireAuth("sign", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("forged token must not reach handler")
	})(rec1, req1)
	assert.Equal(t, http.StatusUnauthorized, rec1.Code)
	assert.Contains(t, rec1.Body.String(), "UNAUTHORIZED")

	// 2. Nil verifier (SSO_AUTHORITY missing) -> fail-closed 401 UNAUTHORIZED
	mwNil := httpInbound.NewAuthMiddleware(NewMockDocumentRepository(), NewMockAuthCacheAdapter(), nil)
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req2.Header.Set("Authorization", "Bearer any.jwt")
	rec2 := httptest.NewRecorder()
	mwNil.RequireAuth("sign", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("bearer token must fail closed when verifier is nil")
	})(rec2, req2)
	assert.Equal(t, http.StatusUnauthorized, rec2.Code)
	assert.Contains(t, rec2.Body.String(), "UNAUTHORIZED")

	// 3. JWKS unreachable -> 503 SERVICE_UNAVAILABLE
	mwDown := httpInbound.NewAuthMiddleware(NewMockDocumentRepository(), NewMockAuthCacheAdapter(), &mockJwtVerifier{
		err: domain.ErrJwksUnavailable,
	})
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req3.Header.Set("Authorization", "Bearer valid.jwt")
	rec3 := httptest.NewRecorder()
	mwDown.RequireAuth("sign", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("must fail closed when JWKS is unavailable")
	})(rec3, req3)
	assert.Equal(t, http.StatusServiceUnavailable, rec3.Code)
	assert.Contains(t, rec3.Body.String(), "SERVICE_UNAVAILABLE")
}

func TestAuthMiddleware_OptionalAuth_IgnoresForgedAndExpiredJwt(t *testing.T) {
	mw := httpInbound.NewAuthMiddleware(NewMockDocumentRepository(), NewMockAuthCacheAdapter(), &mockJwtVerifier{
		err: domain.ErrTokenInvalid,
	})

	var reached bool
	var gotUserID any
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		gotUserID = r.Context().Value(httpInbound.UserIDContextKey)
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", nil)
	req.Header.Set("Authorization", "Bearer forged.jwt.payload")
	rec := httptest.NewRecorder()

	mw.OptionalAuth(handler)(rec, req)

	assert.True(t, reached)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Nil(t, gotUserID, "forged JWT in OptionalAuth must never populate UserIDContextKey")
}

func TestApiKeyCacheItem_DeserializesDotNetCamelCasePayload(t *testing.T) {
	// Matches exact JSON shape written to qs_key:{hash} by .NET ApiKeyAppService (with fractional ISO-8601 offset)
	rawDotNetJson := `{"id":"8f14e45f-ceea-467a-9b12-000000000001","userId":"usr_dotnet_01","scopes":"sign,verify","isActive":true,"expiresAt":"2030-12-31T23:59:59.1234567+00:00"}`

	var item domain.ApiKeyCacheItem
	err := json.Unmarshal([]byte(rawDotNetJson), &item)
	require.NoError(t, err)

	assert.Equal(t, "8f14e45f-ceea-467a-9b12-000000000001", item.ID)
	assert.Equal(t, "usr_dotnet_01", item.UserID)
	assert.Equal(t, "sign,verify", item.Scopes)
	assert.True(t, item.IsActive)
	require.NotNil(t, item.ExpiresAt)
	assert.False(t, item.IsExpired(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)))
	assert.True(t, item.IsExpired(time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC)))
	assert.True(t, item.HasScope("sign"))
	assert.True(t, item.HasScope("verify"))
	assert.Equal(t, "qs_key:abc123hash", redis.BuildApiKeyCacheKey("abc123hash"))

	// Also verify null expiresAt unmarshals cleanly as non-expiring
	var nonExpiring domain.ApiKeyCacheItem
	require.NoError(t, json.Unmarshal([]byte(`{"id":"key-no-exp","userId":"usr_02","scopes":"sign","isActive":true,"expiresAt":null}`), &nonExpiring))
	assert.Nil(t, nonExpiring.ExpiresAt)
	assert.False(t, nonExpiring.IsExpired(time.Now().UTC()))
}

func TestAuthMiddleware_ApiKey_Expired_ReturnsApiKeyExpiredWithoutRecordingUsage(t *testing.T) {
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()

	apiKeySecret := "qs_live_expired_key_001"
	hash := sha256.Sum256([]byte(apiKeySecret))
	hashHex := hex.EncodeToString(hash[:])

	past := time.Now().UTC().Add(-5 * time.Minute)
	mockRepo.ApiKeys[hashHex] = &domain.ApiKeyCacheItem{
		ID:        "key-expired-01",
		UserID:    "user-exp-01",
		Scopes:    "sign,verify",
		IsActive:  true,
		ExpiresAt: &past,
	}

	mw := httpInbound.NewAuthMiddleware(mockRepo, mockCache, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", nil)
	req.Header.Set("X-API-Key", apiKeySecret)
	rec := httptest.NewRecorder()

	mw.RequireAuth("sign", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("expired API key must never reach downstream handler")
	})(rec, req)

	mw.Close()

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), "API_KEY_EXPIRED")
	assert.Equal(t, 0, mockRepo.ApiKeyUsageCalls["key-expired-01"])
}

func TestAuthMiddleware_ApiKey_FutureExpiry_RecordsLastUsedAtWithThrottleAndTypedNilCache(t *testing.T) {
	mockRepo := NewMockDocumentRepository()

	// Simulate degraded Redis startup where a typed-nil *redis.RedisAuthCacheAdapter is passed into ports.AuthCachePort
	var typedNilRedis *redis.RedisAuthCacheAdapter
	var cachePort ports.AuthCachePort = typedNilRedis

	apiKeySecret := "qs_live_active_throttled_001"
	hash := sha256.Sum256([]byte(apiKeySecret))
	hashHex := hex.EncodeToString(hash[:])

	future := time.Now().UTC().Add(24 * time.Hour)
	mockRepo.ApiKeys[hashHex] = &domain.ApiKeyCacheItem{
		ID:        "key-throttle-01",
		UserID:    "user-throttle-01",
		Scopes:    "sign,verify",
		IsActive:  true,
		ExpiresAt: &future,
	}

	mw := httpInbound.NewAuthMiddleware(mockRepo, cachePort, nil)

	handler := mw.RequireAuth("sign", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Fire 10 rapid requests with the same API key within the 60s throttle window
	for range 10 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/json", nil)
		req.Header.Set("X-API-Key", apiKeySecret)
		rec := httptest.NewRecorder()
		handler(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
	}

	// Flush background worker pool deterministically
	mw.Close()

	mockRepo.mu.RLock()
	defer mockRepo.mu.RUnlock()
	assert.Equal(t, 1, mockRepo.ApiKeyUsageCalls["key-throttle-01"], "60s per-key debounce must coalesce burst updates into a single DB write")
	assert.False(t, mockRepo.ApiKeyLastUsed["key-throttle-01"].IsZero())
}

func TestAuthMiddleware_OptionalAuth_ApiKey_EnforcesExpiryAndVerifyScope(t *testing.T) {
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()

	makeKey := func(raw string, item *domain.ApiKeyCacheItem) string {
		h := sha256.Sum256([]byte(raw))
		mockRepo.ApiKeys[hex.EncodeToString(h[:])] = item
		return raw
	}

	past := time.Now().UTC().Add(-1 * time.Hour)
	future := time.Now().UTC().Add(1 * time.Hour)

	expiredSecret := makeKey("qs_live_opt_expired", &domain.ApiKeyCacheItem{
		ID: "key-opt-exp", UserID: "usr-exp", Scopes: "sign,verify", IsActive: true, ExpiresAt: &past,
	})
	signOnlySecret := makeKey("qs_live_opt_signonly", &domain.ApiKeyCacheItem{
		ID: "key-opt-sign", UserID: "usr-sign", Scopes: "sign", IsActive: true, ExpiresAt: &future,
	})
	validVerifySecret := makeKey("qs_live_opt_verify", &domain.ApiKeyCacheItem{
		ID: "key-opt-verify", UserID: "usr-verify", Scopes: "verify", IsActive: true, ExpiresAt: &future,
	})

	mw := httpInbound.NewAuthMiddleware(mockRepo, mockCache, nil)

	runOptional := func(secret string) (any, any) {
		var gotUser, gotKey any
		req := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", nil)
		req.Header.Set("X-API-Key", secret)
		rec := httptest.NewRecorder()
		mw.OptionalAuth(func(w http.ResponseWriter, r *http.Request) {
			gotUser = r.Context().Value(httpInbound.UserIDContextKey)
			gotKey = r.Context().Value(httpInbound.ApiKeyIDContextKey)
			w.WriteHeader(http.StatusOK)
		})(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		return gotUser, gotKey
	}

	// 1. Expired key -> treated as anonymous, no usage recorded
	u1, k1 := runOptional(expiredSecret)
	assert.Nil(t, u1)
	assert.Nil(t, k1)

	// 2. Sign-only key on verify endpoint -> treated as anonymous, no usage recorded
	u2, k2 := runOptional(signOnlySecret)
	assert.Nil(t, u2)
	assert.Nil(t, k2)

	// 3. Valid verify key -> attaches identity and records usage
	u3, k3 := runOptional(validVerifySecret)
	assert.Equal(t, "usr-verify", u3)
	assert.Equal(t, "key-opt-verify", k3)

	mw.Close()

	mockRepo.mu.RLock()
	defer mockRepo.mu.RUnlock()
	assert.Equal(t, 0, mockRepo.ApiKeyUsageCalls["key-opt-exp"])
	assert.Equal(t, 0, mockRepo.ApiKeyUsageCalls["key-opt-sign"])
	assert.Equal(t, 1, mockRepo.ApiKeyUsageCalls["key-opt-verify"])
}
