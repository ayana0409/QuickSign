package unit_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httpAdapter "quicksign/crypto-engine/internal/adapters/inbound/http"
	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/services"
)

func TestDocumentHandler_DownloadPdf_Success(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()

	const userId = "user-owner"
	const docId = "11111111-1111-4111-8111-111111111111"
	const docCode = "DOC-2026-PDF00001"
	pdfPayload := []byte("%PDF-1.7 signed content")

	key, err := storage.SaveSignedDocument(context.Background(), userId, docCode, pdfPayload)
	require.NoError(t, err)

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       userId,
		DocumentCode: docCode,
		DocumentName: "invoice.pdf",
		DocType:      domain.DocumentTypePdf,
		StoragePath:  &key,
		CreatedAt:    time.Now().UTC().Add(-2 * time.Minute),
	}

	handler := httpAdapter.NewDocumentHandler(repo, storage)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
	req.SetPathValue("id", docId)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/pdf", rec.Header().Get("Content-Type"))
	assert.Equal(t, docId, rec.Header().Get("X-Document-Id"))
	assert.Equal(t, docCode, rec.Header().Get("X-Document-Code"))
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "invoice_signed.pdf")
	assert.Equal(t, pdfPayload, rec.Body.Bytes())
}

func TestDocumentHandler_DownloadJson_Success(t *testing.T) {
	repo := NewMockDocumentRepository()
	const userId = "user-owner"
	const docId = "22222222-2222-4222-8222-222222222222"
	const docCode = "DOC-2026-JSON0001"
	const jwsToken = "eyJhbGciOiJSUzI1NiJ9.eyJ0ZXN0IjoxfQ.sig"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:             docId,
		UserID:         userId,
		DocumentCode:   docCode,
		DocumentName:   "payload.json",
		DocType:        domain.DocumentTypeJson,
		SignatureValue: jwsToken,
	}

	handler := httpAdapter.NewDocumentHandler(repo, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
	req.SetPathValue("id", docId)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/jose")
	assert.Equal(t, docId, rec.Header().Get("X-Document-Id"))
	assert.Equal(t, docCode, rec.Header().Get("X-Document-Code"))
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), docCode+".jws")
	assert.Equal(t, jwsToken, rec.Body.String())
}

func TestDocumentHandler_DownloadInvalidUUID_Returns400(t *testing.T) {
	repo := NewMockDocumentRepository()
	handler := httpAdapter.NewDocumentHandler(repo, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/not-a-uuid/download", nil)
	req.SetPathValue("id", "not-a-uuid")
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, "user-owner"))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "INVALID_PAYLOAD")
}

func TestDocumentHandler_DownloadOtherUserDocument_Returns403(t *testing.T) {
	repo := NewMockDocumentRepository()
	const docId = "33333333-3333-4333-8333-333333333333"
	const docCode = "DOC-2026-PRIV0001"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       "user-a",
		DocumentCode: docCode,
		DocType:      domain.DocumentTypeJson,
	}

	handler := httpAdapter.NewDocumentHandler(repo, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
	req.SetPathValue("id", docId)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, "user-b"))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "FORBIDDEN_ACCESS")
}

func TestDocumentHandler_DownloadPdfWithoutStoragePath_OldRecord_Returns404(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()
	const userId = "user-owner"
	const docId = "44444444-4444-4444-8444-444444444444"
	const docCode = "DOC-2026-OLD00001"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       userId,
		DocumentCode: docCode,
		DocType:      domain.DocumentTypePdf,
		StoragePath:  nil,
		CreatedAt:    time.Now().UTC().Add(-5 * time.Minute),
	}

	handler := httpAdapter.NewDocumentHandler(repo, storage)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
	req.SetPathValue("id", docId)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusNotFound, rec.Code)
	assert.Contains(t, rec.Body.String(), "DOCUMENT_NOT_FOUND")
}

func TestDocumentHandler_DownloadPdfPendingAsyncUpload_Returns503WithRetryAfter(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()
	const userId = "user-owner"
	const docId = "55555555-5555-4555-8555-555555555555"
	const docCode = "DOC-2026-SYNC0001"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       userId,
		DocumentCode: docCode,
		DocType:      domain.DocumentTypePdf,
		StoragePath:  nil,
		CreatedAt:    time.Now().UTC(),
	}

	handler := httpAdapter.NewDocumentHandler(repo, storage)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
	req.SetPathValue("id", docId)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "2", rec.Header().Get("Retry-After"))
	assert.Contains(t, rec.Body.String(), "SERVICE_UNAVAILABLE")
	assert.Contains(t, rec.Body.String(), "storage_sync_pending")
}

func TestDocumentHandler_S3Outage_Returns503(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()
	storage.readErr = errors.New("connection refused")

	const userId = "user-owner"
	const docId = "66666666-6666-4666-8666-666666666666"
	const docCode = "DOC-2026-OUT00001"
	path := "quicksign/signed/user-owner/DOC-2026-OUT00001.pdf"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       userId,
		DocumentCode: docCode,
		DocType:      domain.DocumentTypePdf,
		StoragePath:  &path,
	}

	handler := httpAdapter.NewDocumentHandler(repo, storage)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
	req.SetPathValue("id", docId)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Contains(t, rec.Body.String(), "SERVICE_UNAVAILABLE")
}

func TestDocumentHandler_DownloadPdf_SanitizesAndEncodesUtf8Filename(t *testing.T) {
	tests := []struct {
		name            string
		docName         string
		expectedContain string
		forbiddenSubstr string
	}{
		{
			name:            "Vietnamese filename with uppercase .PDF extension",
			docName:         "Hợp đồng_2026.PDF",
			expectedContain: "filename*=UTF-8''H%E1%BB%A3p%20%C4%91%E1%BB%93ng_2026_signed.pdf",
			forbiddenSubstr: ".PDF",
		},
		{
			name:            "header injection and path traversal stripped",
			docName:         `../../secret"; filename="evil.exe` + "\r\n.pdf",
			expectedContain: `filename="secret filename=evil.exe_signed.pdf"`,
			forbiddenSubstr: "..",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := NewMockDocumentRepository()
			storage := newMockS3Storage()

			const userId = "user-owner"
			const docId = "77777777-7777-4777-8777-777777777777"
			const docCode = "DOC-2026-FN00001"
			key, err := storage.SaveSignedDocument(context.Background(), userId, docCode, []byte("%PDF-1.7"))
			require.NoError(t, err)

			repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
				ID:           docId,
				UserID:       userId,
				DocumentCode: docCode,
				DocumentName: tc.docName,
				DocType:      domain.DocumentTypePdf,
				StoragePath:  &key,
			}

			handler := httpAdapter.NewDocumentHandler(repo, storage)
			req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
			req.SetPathValue("id", docId)
			req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

			rec := httptest.NewRecorder()
			handler.HandleDownloadDocument(rec, req)

			assert.Equal(t, http.StatusOK, rec.Code)
			cd := rec.Header().Get("Content-Disposition")
			assert.Contains(t, cd, tc.expectedContain)
			assert.NotContains(t, cd, tc.forbiddenSubstr)
			assert.NotContains(t, cd, "\r")
			assert.NotContains(t, cd, "\n")
		})
	}
}

func TestDocumentHandler_DownloadByCode_Pdf_SuccessAndNormalizesLowercase(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()

	const userId = "user-owner"
	const docId = "88888888-8888-4888-8888-888888888888"
	const docCode = "DOC-2026-A1B2C3D4"
	pdfPayload := []byte("%PDF-1.7 invoice bytes")

	key, err := storage.SaveSignedDocument(context.Background(), userId, docCode, pdfPayload)
	require.NoError(t, err)

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       userId,
		DocumentCode: docCode,
		DocumentName: "hoa_don.pdf",
		DocType:      domain.DocumentTypePdf,
		StoragePath:  &key,
	}

	handler := httpAdapter.NewDocumentHandler(repo, storage)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/code/doc-2026-a1b2c3d4/download", nil)
	req.SetPathValue("documentCode", "doc-2026-a1b2c3d4")
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocumentByCode(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/pdf", rec.Header().Get("Content-Type"))
	assert.Equal(t, docId, rec.Header().Get("X-Document-Id"))
	assert.Equal(t, docCode, rec.Header().Get("X-Document-Code"))
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, pdfPayload, rec.Body.Bytes())
}

func TestDocumentHandler_DownloadByCode_Json_Success(t *testing.T) {
	repo := NewMockDocumentRepository()
	const userId = "user-owner"
	const docId = "99999999-9999-4999-8999-999999999999"
	const docCode = "DOC-2026-ABCD0001"
	const jwsToken = "eyJhbGciOiJSUzI1NiJ9.eyJ0ZXN0IjoxfQ.sig"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:             docId,
		UserID:         userId,
		DocumentCode:   docCode,
		DocumentName:   "payload.json",
		DocType:        domain.DocumentTypeJson,
		SignatureValue: jwsToken,
	}

	handler := httpAdapter.NewDocumentHandler(repo, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/code/"+docCode+"/download", nil)
	req.SetPathValue("documentCode", docCode)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocumentByCode(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/jose")
	assert.Equal(t, docId, rec.Header().Get("X-Document-Id"))
	assert.Equal(t, docCode, rec.Header().Get("X-Document-Code"))
	assert.Equal(t, jwsToken, rec.Body.String())
}

func TestDocumentHandler_DownloadByCode_ValidationAndAuthErrors(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()
	const ownerId = "user-owner"
	const docId = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	const docCode = "DOC-2026-ABCD1234"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       ownerId,
		DocumentCode: docCode,
		DocType:      domain.DocumentTypePdf,
		StoragePath:  nil,
		CreatedAt:    time.Now().UTC(),
	}

	handler := httpAdapter.NewDocumentHandler(repo, storage)

	t.Run("invalid code format returns 400", func(t *testing.T) {
		for _, bad := range []string{"bad-code", "DOC-26-ABCD1234", "DOC-2026-ZZZZZZZZ", "../etc/passwd"} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/code/invalid/download", nil)
			req.SetPathValue("documentCode", bad)
			req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, ownerId))

			rec := httptest.NewRecorder()
			handler.HandleDownloadDocumentByCode(rec, req)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			assert.Contains(t, rec.Body.String(), "INVALID_PAYLOAD")
		}
	})

	t.Run("non-existent valid code returns 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/code/DOC-2026-DEADBEEF/download", nil)
		req.SetPathValue("documentCode", "DOC-2026-DEADBEEF")
		req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, ownerId))

		rec := httptest.NewRecorder()
		handler.HandleDownloadDocumentByCode(rec, req)
		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.Contains(t, rec.Body.String(), "DOCUMENT_NOT_FOUND")
	})

	t.Run("cross-owner returns 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/code/"+docCode+"/download", nil)
		req.SetPathValue("documentCode", docCode)
		req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, "other-user"))

		rec := httptest.NewRecorder()
		handler.HandleDownloadDocumentByCode(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.Contains(t, rec.Body.String(), "FORBIDDEN_ACCESS")
	})

	t.Run("pending async upload returns 503 with Retry-After", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/code/"+docCode+"/download", nil)
		req.SetPathValue("documentCode", docCode)
		req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, ownerId))

		rec := httptest.NewRecorder()
		handler.HandleDownloadDocumentByCode(rec, req)
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
		assert.Equal(t, "2", rec.Header().Get("Retry-After"))
		assert.Contains(t, rec.Body.String(), "SERVICE_UNAVAILABLE")
	})
}

func TestRouter_SignAndDownload_HeadersScopesCorsAndRateLimitIsolation(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	mockVault := newMockVaultKeyStore()
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()
	mockStorage := newMockS3Storage()
	mockPdf := &MockPdfCryptoPort{}
	mockJws := &MockJwsCryptoPort{}

	const ownerId = "user-partner-01"
	const certId = "cert-partner-01"
	vaultPath := "quicksign/users/" + ownerId + "/keys/" + certId
	require.NoError(t, mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM)))

	mockRepo.Certificates[certId] = &domain.CertificateEntity{
		ID:           certId,
		UserID:       ownerId,
		SubjectName:  "QuickBite Invoice Signer",
		SerialNumber: "2026",
		Algorithm:    domain.AlgorithmRSA2048,
		PublicKeyPEM: certPEM,
		VaultKeyPath: vaultPath,
		Status:       "ACTIVE",
		ExpiresAt:    time.Now().Add(24 * time.Hour),
	}

	signKeySecret := "qs_live_partner_sign_secret"
	signHash := sha256.Sum256([]byte(signKeySecret))
	mockRepo.ApiKeys[hex.EncodeToString(signHash[:])] = &domain.ApiKeyCacheItem{
		ID:       "key-sign-01",
		UserID:   ownerId,
		Scopes:   "sign,verify",
		IsActive: true,
	}

	verifyOnlySecret := "qs_live_partner_verify_only"
	verifyHash := sha256.Sum256([]byte(verifyOnlySecret))
	mockRepo.ApiKeys[hex.EncodeToString(verifyHash[:])] = &domain.ApiKeyCacheItem{
		ID:       "key-verify-01",
		UserID:   ownerId,
		Scopes:   "verify",
		IsActive: true,
	}

	signingSvc, err := services.NewSigningService(mockVault, mockRepo, mockPdf, mockJws, "http://localhost:3000")
	require.NoError(t, err)

	jwtVerifier := &mockJwtVerifier{
		claims: &domain.JwtUserClaims{Subject: ownerId},
	}
	authMw := httpAdapter.NewAuthMiddleware(mockRepo, mockCache, jwtVerifier)
	defer authMw.Close()

	signLimiter := httpAdapter.NewShardedRateLimiter(60, 2)
	defer signLimiter.Stop()

	extractor, err := httpAdapter.NewClientIPExtractor([]string{"10.0.0.0/8"})
	require.NoError(t, err)

	router := httpAdapter.NewRouter(httpAdapter.RouterConfig{
		AuthMiddleware:  authMw,
		SignHandler:     httpAdapter.NewSignHandler(signingSvc),
		DocumentHandler: httpAdapter.NewDocumentHandler(mockRepo, mockStorage),
		IPExtractor:     extractor,
		SignLimiter:     signLimiter,
		DevMode:         true,
	})

	// 1. CORS exposes X-Document-Id alongside X-Document-Code and Content-Disposition
	corsReq := httptest.NewRequest(http.MethodOptions, "/api/v1/sign/pdf", nil)
	corsRec := httptest.NewRecorder()
	router.ServeHTTP(corsRec, corsReq)
	assert.Equal(t, http.StatusNoContent, corsRec.Code)
	assert.Equal(t, "Content-Disposition, X-Document-Code, X-Document-Id", corsRec.Header().Get("Access-Control-Expose-Headers"))

	// 2. POST /api/v1/sign/pdf returns X-Document-Id (valid UUID matching stored entity) and X-Document-Code
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "invoice.pdf")
	require.NoError(t, err)
	_, err = fw.Write([]byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"))
	require.NoError(t, err)
	require.NoError(t, mw.Close())

	pdfReq := httptest.NewRequest(http.MethodPost, "/api/v1/sign/pdf", &body)
	pdfReq.Header.Set("Content-Type", mw.FormDataContentType())
	pdfReq.Header.Set("X-API-Key", signKeySecret)
	pdfReq.RemoteAddr = "10.0.0.5:1234"
	pdfReq.Header.Set("CF-Connecting-IP", "203.0.113.50")

	pdfRec := httptest.NewRecorder()
	router.ServeHTTP(pdfRec, pdfReq)

	require.Equal(t, http.StatusOK, pdfRec.Code)
	pdfDocId := pdfRec.Header().Get("X-Document-Id")
	pdfDocCode := pdfRec.Header().Get("X-Document-Code")
	_, parseErr := uuid.Parse(pdfDocId)
	assert.NoError(t, parseErr)
	assert.Regexp(t, `^DOC-\d{4}-[A-F0-9]{8}$`, pdfDocCode)
	storedPdf, ok := mockRepo.SignedDocuments[pdfDocCode]
	require.True(t, ok)
	assert.Equal(t, storedPdf.ID, pdfDocId)

	// Re-store private key in mockVault because SignPdf zeroes the returned slice via memguard.ZeroBytes.
	require.NoError(t, mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM)))

	// 3. POST /api/v1/sign/json returns X-Document-Id header and documentId JSON field
	jsonReq := httptest.NewRequest(http.MethodPost, "/api/v1/sign/json", strings.NewReader(`{"payload":{"invoiceNo":"INV-01"}}`))
	jsonReq.Header.Set("Content-Type", "application/json")
	jsonReq.Header.Set("X-API-Key", signKeySecret)
	jsonReq.RemoteAddr = "10.0.0.5:1234"
	jsonReq.Header.Set("CF-Connecting-IP", "203.0.113.50")

	jsonRec := httptest.NewRecorder()
	router.ServeHTTP(jsonRec, jsonReq)

	require.Equal(t, http.StatusOK, jsonRec.Code)
	jsonDocId := jsonRec.Header().Get("X-Document-Id")
	jsonDocCode := jsonRec.Header().Get("X-Document-Code")
	_, parseErr = uuid.Parse(jsonDocId)
	assert.NoError(t, parseErr)

	var jsonBody map[string]any
	require.NoError(t, json.Unmarshal(jsonRec.Body.Bytes(), &jsonBody))
	assert.Equal(t, jsonDocId, jsonBody["documentId"])
	assert.Equal(t, jsonDocCode, jsonBody["documentCode"])

	// 4. Verify-only API Key is rejected with 403 API_KEY_SCOPE_INSUFFICIENT on both download endpoints
	for _, target := range []string{
		"/api/v1/documents/" + jsonDocId + "/download",
		"/api/v1/documents/code/" + jsonDocCode + "/download",
	} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("X-API-Key", verifyOnlySecret)
		req.RemoteAddr = "10.0.0.5:1234"
		req.Header.Set("CF-Connecting-IP", "198.51.100.20")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.Contains(t, rec.Body.String(), "API_KEY_SCOPE_INSUFFICIENT")
	}

	// 5. Bearer JWT and sign-scoped API Key succeed on download endpoints, and exhausting "download" burst (2) does not block "sign"
	dlByCodeReq := httptest.NewRequest(http.MethodGet, "/api/v1/documents/code/"+jsonDocCode+"/download", nil)
	dlByCodeReq.Header.Set("X-API-Key", signKeySecret)
	dlByCodeReq.RemoteAddr = "10.0.0.5:1234"
	dlByCodeReq.Header.Set("CF-Connecting-IP", "203.0.113.50")
	dlByCodeRec := httptest.NewRecorder()
	router.ServeHTTP(dlByCodeRec, dlByCodeReq)
	assert.Equal(t, http.StatusOK, dlByCodeRec.Code)
	assert.Equal(t, jsonDocId, dlByCodeRec.Header().Get("X-Document-Id"))

	dlByIdReq := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+jsonDocId+"/download", nil)
	dlByIdReq.Header.Set("Authorization", "Bearer valid-jwt")
	dlByIdReq.RemoteAddr = "10.0.0.5:1234"
	dlByIdReq.Header.Set("CF-Connecting-IP", "203.0.113.50")
	dlByIdRec := httptest.NewRecorder()
	router.ServeHTTP(dlByIdRec, dlByIdReq)
	assert.Equal(t, http.StatusOK, dlByIdRec.Code)

	// 3rd download from 203.0.113.50 hits the "download" bucket limit (burst=2)
	dlBlockedReq := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+jsonDocId+"/download", nil)
	dlBlockedReq.Header.Set("X-API-Key", signKeySecret)
	dlBlockedReq.RemoteAddr = "10.0.0.5:1234"
	dlBlockedReq.Header.Set("CF-Connecting-IP", "203.0.113.50")
	dlBlockedRec := httptest.NewRecorder()
	router.ServeHTTP(dlBlockedRec, dlBlockedReq)
	assert.Equal(t, http.StatusTooManyRequests, dlBlockedRec.Code)

	// Same IP 203.0.113.50 can still sign? Sign already used 2 tokens above, so test with a fresh IP:
	// exhaust download bucket on 203.0.113.99, then verify /sign/json still succeeds on 203.0.113.99.
	for range 2 {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+jsonDocId+"/download", nil)
		r.Header.Set("X-API-Key", signKeySecret)
		r.RemoteAddr = "10.0.0.5:1234"
		r.Header.Set("CF-Connecting-IP", "203.0.113.99")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		assert.Equal(t, http.StatusOK, rec.Code)
	}
	require.NoError(t, mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM)))
	stillSignReq := httptest.NewRequest(http.MethodPost, "/api/v1/sign/json", strings.NewReader(`{"payload":{"invoiceNo":"INV-02"}}`))
	stillSignReq.Header.Set("Content-Type", "application/json")
	stillSignReq.Header.Set("X-API-Key", signKeySecret)
	stillSignReq.RemoteAddr = "10.0.0.5:1234"
	stillSignReq.Header.Set("CF-Connecting-IP", "203.0.113.99")
	stillSignRec := httptest.NewRecorder()
	router.ServeHTTP(stillSignRec, stillSignReq)
	assert.Equal(t, http.StatusOK, stillSignRec.Code)
}
