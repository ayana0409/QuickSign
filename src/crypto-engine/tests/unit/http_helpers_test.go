package unit_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httpAdapter "quicksign/crypto-engine/internal/adapters/inbound/http"
	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
)

type captureVerifyUseCase struct {
	lastInput domain.VerifyFileInput
	lastIP    string
}

func (c *captureVerifyUseCase) VerifyFile(_ context.Context, input domain.VerifyFileInput) (*domain.VerifyResult, error) {
	c.lastInput = input
	c.lastIP = input.VerifierIP
	return &domain.VerifyResult{IsValid: true, ValidationStatus: domain.StatusValid}, nil
}

func (c *captureVerifyUseCase) VerifyByCode(_ context.Context, _ string, verifierIP string, _ string) (*domain.VerifyResult, error) {
	c.lastIP = verifierIP
	return &domain.VerifyResult{IsValid: true, ValidationStatus: domain.StatusCodeExistsUnverified}, nil
}

type noopSigningUseCase struct{}

func (n *noopSigningUseCase) SignPdf(_ context.Context, _ domain.SignPdfInput) (*domain.SignPdfOutput, error) {
	return &domain.SignPdfOutput{DocumentCode: "DOC-2026-SIZE01", SignedBytes: []byte("%PDF-1.7")}, nil
}

func (n *noopSigningUseCase) SignJson(_ context.Context, _ domain.SignJsonInput) (*domain.SignJsonOutput, error) {
	return &domain.SignJsonOutput{DocumentCode: "DOC-2026-SIZE02"}, nil
}

var _ ports.DocumentVerificationUseCase = (*captureVerifyUseCase)(nil)
var _ ports.DocumentSigningUseCase = (*noopSigningUseCase)(nil)

func TestClientIPExtractor_AntiSpoofing(t *testing.T) {
	t.Run("fail-closed when trusted proxies list is empty", func(t *testing.T) {
		extractor, err := httpAdapter.NewClientIPExtractor(nil)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/verify/code/DOC-1", nil)
		req.RemoteAddr = "198.51.100.42:54321"
		req.Header.Set("X-Forwarded-For", "1.2.3.4")
		req.Header.Set("X-Real-IP", "5.6.7.8")

		assert.Equal(t, "198.51.100.42", extractor.Extract(req))
	})

	t.Run("ignores X-Forwarded-For from untrusted peer", func(t *testing.T) {
		extractor, err := httpAdapter.NewClientIPExtractor([]string{"10.0.0.0/8"})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/verify/code/DOC-1", nil)
		req.RemoteAddr = "203.0.113.99:12345"
		req.Header.Set("X-Forwarded-For", "1.2.3.4")

		assert.Equal(t, "203.0.113.99", extractor.Extract(req))
	})

	t.Run("walks X-Forwarded-For right-to-left when peer is trusted proxy", func(t *testing.T) {
		extractor, err := httpAdapter.NewClientIPExtractor([]string{"10.0.0.0/8", "172.16.0.0/12"})
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/verify/code/DOC-1", nil)
		req.RemoteAddr = "10.0.0.5:8080"
		// Attacker injected 9.9.9.9 on the left; real client 203.0.113.5 passed through internal proxy 172.16.0.2
		req.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.5, 172.16.0.2")

		assert.Equal(t, "203.0.113.5", extractor.Extract(req))
	})

	t.Run("invalid CIDR returns error", func(t *testing.T) {
		_, err := httpAdapter.NewClientIPExtractor([]string{"not-a-cidr"})
		require.Error(t, err)
	})
}

func TestHttpHandlers_MaxUploadBytes_RejectsOversizedRequestsWith413(t *testing.T) {
	oversized := bytes.Repeat([]byte("A"), int(httpAdapter.MaxUploadRequestBytes)+128)

	t.Run("HandleVerifyFile rejects oversized raw payload with 413 INVALID_PAYLOAD", func(t *testing.T) {
		uc := &captureVerifyUseCase{}
		handler := httpAdapter.NewVerifyHandler(uc)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", bytes.NewReader(oversized))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		handler.HandleVerifyFile(rec, req)

		assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
		assert.Contains(t, rec.Body.String(), "INVALID_PAYLOAD")
	})

	t.Run("HandleSignPdf rejects oversized multipart request with 413 INVALID_PAYLOAD", func(t *testing.T) {
		handler := httpAdapter.NewSignHandler(&noopSigningUseCase{})

		var mpBuf bytes.Buffer
		writer := multipart.NewWriter(&mpBuf)
		part, err := writer.CreateFormFile("file", "oversized.pdf")
		require.NoError(t, err)
		_, err = part.Write(oversized)
		require.NoError(t, err)
		require.NoError(t, writer.Close())

		req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", &mpBuf)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, "user-size-01"))
		rec := httptest.NewRecorder()

		handler.HandleSignPdf(rec, req)

		assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
		assert.Contains(t, rec.Body.String(), "INVALID_PAYLOAD")
	})

	t.Run("HandleSignPdf rejects 25 MB + 1 byte PDF inside multipart under MaxUploadRequestBytes", func(t *testing.T) {
		handler := httpAdapter.NewSignHandler(&noopSigningUseCase{})
		justOverPdfLimit := bytes.Repeat([]byte("P"), int(httpAdapter.MaxPdfUploadBytes)+1)

		var mpBuf bytes.Buffer
		writer := multipart.NewWriter(&mpBuf)
		part, err := writer.CreateFormFile("file", "just-over.pdf")
		require.NoError(t, err)
		_, err = part.Write(justOverPdfLimit)
		require.NoError(t, err)
		require.NoError(t, writer.Close())

		req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", &mpBuf)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, "user-size-02"))
		rec := httptest.NewRecorder()

		handler.HandleSignPdf(rec, req)

		assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
		assert.Contains(t, rec.Body.String(), "INVALID_PAYLOAD")
	})

	t.Run("HandleVerifyFile rejects 25 MB + 1 byte PDF inside multipart under MaxUploadRequestBytes", func(t *testing.T) {
		handler := httpAdapter.NewVerifyHandler(&captureVerifyUseCase{})
		justOverPdfLimit := bytes.Repeat([]byte("V"), int(httpAdapter.MaxPdfUploadBytes)+1)

		var mpBuf bytes.Buffer
		writer := multipart.NewWriter(&mpBuf)
		part, err := writer.CreateFormFile("file", "just-over-verify.pdf")
		require.NoError(t, err)
		_, err = part.Write(justOverPdfLimit)
		require.NoError(t, err)
		require.NoError(t, writer.Close())

		req := httptest.NewRequest(http.MethodPost, "/api/v1/verify/file", &mpBuf)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		rec := httptest.NewRecorder()

		handler.HandleVerifyFile(rec, req)

		assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
		assert.Contains(t, rec.Body.String(), "INVALID_PAYLOAD")
	})

	t.Run("HandleSignJson rejects payload exceeding MaxJsonSignRequestBytes with 413 INVALID_PAYLOAD", func(t *testing.T) {
		handler := httpAdapter.NewSignHandler(&noopSigningUseCase{})
		oversizedJson := append([]byte(`{"payload":{"data":"`), bytes.Repeat([]byte("a"), int(httpAdapter.MaxJsonSignRequestBytes)+128)...)
		oversizedJson = append(oversizedJson, []byte(`"}}`)...)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/sign/json", bytes.NewReader(oversizedJson))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, "user-json-01"))
		rec := httptest.NewRecorder()

		handler.HandleSignJson(rec, req)

		assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
		assert.Contains(t, rec.Body.String(), "INVALID_PAYLOAD")
	})
}

func TestRouter_CorsAllowedOrigins(t *testing.T) {
	t.Run("production restricts CORS to configured origins and sets Vary: Origin", func(t *testing.T) {
		router := httpAdapter.NewRouter(httpAdapter.RouterConfig{
			AllowedOrigins: []string{"https://quicksign.thuandd.io.vn"},
			DevMode:        false,
		})

		allowedReq := httptest.NewRequest(http.MethodGet, "/health", nil)
		allowedReq.Header.Set("Origin", "https://quicksign.thuandd.io.vn")
		allowedRec := httptest.NewRecorder()
		router.ServeHTTP(allowedRec, allowedReq)
		assert.Equal(t, "https://quicksign.thuandd.io.vn", allowedRec.Header().Get("Access-Control-Allow-Origin"))
		assert.Equal(t, "Origin", allowedRec.Header().Get("Vary"))

		unknownReq := httptest.NewRequest(http.MethodGet, "/health", nil)
		unknownReq.Header.Set("Origin", "https://evil.example.com")
		unknownRec := httptest.NewRecorder()
		router.ServeHTTP(unknownRec, unknownReq)
		assert.Empty(t, unknownRec.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("development with empty allowlist falls back to wildcard", func(t *testing.T) {
		router := httpAdapter.NewRouter(httpAdapter.RouterConfig{
			DevMode: true,
		})

		req := httptest.NewRequest(http.MethodGet, "/health", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))
	})
}
