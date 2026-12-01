package unit_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httpAdapter "quicksign/crypto-engine/internal/adapters/inbound/http"
)

func TestShardedRateLimiter_IsolatesVerifyFromSignAndDifferentIPs(t *testing.T) {
	verifyFileLimiter := httpAdapter.NewShardedRateLimiter(30, 2)
	defer verifyFileLimiter.Stop()

	verifyCodeLimiter := httpAdapter.NewShardedRateLimiter(60, 3)
	defer verifyCodeLimiter.Stop()

	signLimiter := httpAdapter.NewShardedRateLimiter(60, 2)
	defer signLimiter.Stop()

	extractor, err := httpAdapter.NewClientIPExtractor([]string{"10.0.0.0/8"})
	require.NoError(t, err)

	okHandler := func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}

	verifyFileMw := httpAdapter.RateLimitMiddleware("verify-file", verifyFileLimiter, extractor, okHandler)
	verifyCodeMw := httpAdapter.RateLimitMiddleware("verify-code", verifyCodeLimiter, extractor, okHandler)
	signMw := httpAdapter.RateLimitMiddleware("sign", signLimiter, extractor, okHandler)

	// Exhaust verify-file burst (2) for IP 203.0.113.10
	for range 2 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", nil)
		req.RemoteAddr = "10.0.0.5:1234"
		req.Header.Set("CF-Connecting-IP", "203.0.113.10")
		rec := httptest.NewRecorder()
		verifyFileMw(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code)
	}

	// 3rd verify-file from 203.0.113.10 must return 429 RATE_LIMIT_EXCEEDED
	blockedReq := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", nil)
	blockedReq.RemoteAddr = "10.0.0.5:1234"
	blockedReq.Header.Set("CF-Connecting-IP", "203.0.113.10")
	blockedRec := httptest.NewRecorder()
	verifyFileMw(blockedRec, blockedReq)
	assert.Equal(t, http.StatusTooManyRequests, blockedRec.Code)
	assert.Contains(t, blockedRec.Body.String(), "RATE_LIMIT_EXCEEDED")
	assert.NotEmpty(t, blockedRec.Header().Get("Retry-After"))

	// Same IP 203.0.113.10 calling verify-code and sign must still succeed (isolated buckets)
	codeReq := httptest.NewRequest(http.MethodGet, "/api/v1/verify/code/DOC-1", nil)
	codeReq.RemoteAddr = "10.0.0.5:1234"
	codeReq.Header.Set("CF-Connecting-IP", "203.0.113.10")
	codeRec := httptest.NewRecorder()
	verifyCodeMw(codeRec, codeReq)
	assert.Equal(t, http.StatusOK, codeRec.Code)

	signReq := httptest.NewRequest(http.MethodPost, "/api/v1/sign/json", nil)
	signReq.RemoteAddr = "10.0.0.5:1234"
	signReq.Header.Set("CF-Connecting-IP", "203.0.113.10")
	signRec := httptest.NewRecorder()
	signMw(signRec, signReq)
	assert.Equal(t, http.StatusOK, signRec.Code)

	// Different IP 198.51.100.7 calling verify-file must still succeed
	otherReq := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", nil)
	otherReq.RemoteAddr = "10.0.0.5:1234"
	otherReq.Header.Set("CF-Connecting-IP", "198.51.100.7")
	otherRec := httptest.NewRecorder()
	verifyFileMw(otherRec, otherReq)
	assert.Equal(t, http.StatusOK, otherRec.Code)
}

func TestRateLimitMiddleware_IgnoresSpoofedHeadersFromUntrustedPeer(t *testing.T) {
	limiter := httpAdapter.NewShardedRateLimiter(30, 1)
	defer limiter.Stop()

	extractor, err := httpAdapter.NewClientIPExtractor([]string{"10.0.0.0/8"})
	require.NoError(t, err)

	mw := httpAdapter.RateLimitMiddleware("verify-file", limiter, extractor, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// Untrusted peer 192.0.2.50 tries to spoof different CF-Connecting-IP values
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", nil)
	req1.RemoteAddr = "192.0.2.50:4000"
	req1.Header.Set("CF-Connecting-IP", "1.1.1.1")
	rec1 := httptest.NewRecorder()
	mw(rec1, req1)
	assert.Equal(t, http.StatusOK, rec1.Code)

	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", nil)
	req2.RemoteAddr = "192.0.2.50:4001"
	req2.Header.Set("CF-Connecting-IP", "8.8.8.8")
	rec2 := httptest.NewRecorder()
	mw(rec2, req2)
	assert.Equal(t, http.StatusTooManyRequests, rec2.Code)
}

func TestShardedRateLimiter_ConcurrentAccessAndStop(t *testing.T) {
	limiter := httpAdapter.NewShardedRateLimiter(600, 50)

	var wg sync.WaitGroup
	for i := range 50 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 20 {
				limiter.Allow("verify-code:203.0.113.1")
			}
		}(i)
	}
	wg.Wait()

	assert.NotPanics(t, func() {
		limiter.Stop()
		limiter.Stop()
	})
}
