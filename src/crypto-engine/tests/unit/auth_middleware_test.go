package unit_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"quicksign/crypto-engine/internal/adapters/outbound/redis"
	httpInbound "quicksign/crypto-engine/internal/adapters/inbound/http"
	"quicksign/crypto-engine/internal/core/domain"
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
	// Matches exact JSON shape written to qs_key:{hash} by .NET ApiKeyAppService
	rawDotNetJson := `{"id":"8f14e45f-ceea-467a-9b12-000000000001","userId":"usr_dotnet_01","scopes":"sign,verify","isActive":true}`

	var item domain.ApiKeyCacheItem
	err := json.Unmarshal([]byte(rawDotNetJson), &item)
	require.NoError(t, err)

	assert.Equal(t, "8f14e45f-ceea-467a-9b12-000000000001", item.ID)
	assert.Equal(t, "usr_dotnet_01", item.UserID)
	assert.Equal(t, "sign,verify", item.Scopes)
	assert.True(t, item.IsActive)
	assert.True(t, item.HasScope("sign"))
	assert.True(t, item.HasScope("verify"))
	assert.Equal(t, "qs_key:abc123hash", redis.BuildApiKeyCacheKey("abc123hash"))
}
