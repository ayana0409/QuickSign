package unit_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	httpAdapter "quicksign/crypto-engine/internal/adapters/inbound/http"
	"quicksign/crypto-engine/internal/core/domain"
)

func TestDocumentHandler_DownloadPdf_Success(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()

	const userId = "user-owner"
	const docId = "doc-pdf-1"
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
	}

	handler := httpAdapter.NewDocumentHandler(repo, storage)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+docId+"/download", nil)
	req.SetPathValue("id", docId)
	req = req.WithContext(context.WithValue(req.Context(), httpAdapter.UserIDContextKey, userId))

	rec := httptest.NewRecorder()
	handler.HandleDownloadDocument(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "application/pdf", rec.Header().Get("Content-Type"))
	assert.Equal(t, docCode, rec.Header().Get("X-Document-Code"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), "invoice_signed.pdf")
	assert.Equal(t, pdfPayload, rec.Body.Bytes())
}

func TestDocumentHandler_DownloadJson_Success(t *testing.T) {
	repo := NewMockDocumentRepository()
	const userId = "user-owner"
	const docId = "doc-json-1"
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
	assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")
	assert.Contains(t, rec.Header().Get("Content-Disposition"), docCode+"_signed.json")
	assert.Equal(t, jwsToken, rec.Body.String())
}

func TestDocumentHandler_DownloadOtherUserDocument_Returns403(t *testing.T) {
	repo := NewMockDocumentRepository()
	const docId = "doc-private-1"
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

func TestDocumentHandler_DownloadPdfWithoutStoragePath_Returns404(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()
	const userId = "user-owner"
	const docId = "doc-legacy-1"
	const docCode = "DOC-2026-OLD00001"

	repo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:           docId,
		UserID:       userId,
		DocumentCode: docCode,
		DocType:      domain.DocumentTypePdf,
		StoragePath:  nil,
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

func TestDocumentHandler_S3Outage_Returns503(t *testing.T) {
	repo := NewMockDocumentRepository()
	storage := newMockS3Storage()
	storage.readErr = errors.New("connection refused")

	const userId = "user-owner"
	const docId = "doc-outage-1"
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
