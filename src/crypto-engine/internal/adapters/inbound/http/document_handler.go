package http

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
)

// DocumentHandler handles downloading previously signed PDF and JSON documents.
type DocumentHandler struct {
	repoPort    ports.DocumentRepositoryPort
	storagePort ports.DocumentStoragePort
}

// NewDocumentHandler constructs a new DocumentHandler.
func NewDocumentHandler(repoPort ports.DocumentRepositoryPort, storagePort ports.DocumentStoragePort) *DocumentHandler {
	return &DocumentHandler{
		repoPort:    repoPort,
		storagePort: storagePort,
	}
}

// HandleDownloadDocument processes GET /api/v1/documents/{id}/download.
func (h *DocumentHandler) HandleDownloadDocument(w http.ResponseWriter, r *http.Request) {
	userId, _ := r.Context().Value(UserIDContextKey).(string)
	if strings.TrimSpace(userId) == "" {
		WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing user context.", nil)
		return
	}

	docId := strings.TrimSpace(r.PathValue("id"))
	if docId == "" {
		WriteError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Document ID is required.", nil)
		return
	}

	doc, err := h.repoPort.GetSignedDocumentByID(r.Context(), docId)
	if err != nil {
		if errors.Is(err, domain.ErrDocumentNotFound) {
			WriteError(w, http.StatusNotFound, "DOCUMENT_NOT_FOUND", "Signed document not found.", nil)
			return
		}
		WriteError(w, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to load document metadata.", nil)
		return
	}

	if doc.UserID != userId {
		WriteError(w, http.StatusForbidden, "FORBIDDEN_ACCESS", "You do not have permission to download this document.", nil)
		return
	}

	if doc.DocType == domain.DocumentTypeJson {
		fileName := fmt.Sprintf("%s_signed.json", doc.DocumentCode)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", fileName))
		w.Header().Set("X-Document-Code", doc.DocumentCode)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(doc.SignatureValue))
		return
	}

	if h.storagePort == nil || doc.StoragePath == nil || strings.TrimSpace(*doc.StoragePath) == "" {
		WriteError(w, http.StatusNotFound, "DOCUMENT_NOT_FOUND", "Signed PDF file is not available in S3 storage.", nil)
		return
	}

	pdfBytes, err := h.storagePort.ReadSignedDocument(r.Context(), *doc.StoragePath)
	if err != nil {
		if errors.Is(err, domain.ErrDocumentNotFound) {
			WriteError(w, http.StatusNotFound, "DOCUMENT_NOT_FOUND", "Signed PDF file could not be found in S3 storage.", nil)
			return
		}
		WriteError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "Unable to retrieve signed PDF from S3 storage.", nil)
		return
	}

	baseName := strings.TrimSuffix(doc.DocumentName, ".pdf")
	if strings.TrimSpace(baseName) == "" {
		baseName = doc.DocumentCode
	}
	signedFileName := fmt.Sprintf("%s_signed.pdf", baseName)

	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", signedFileName))
	w.Header().Set("X-Document-Code", doc.DocumentCode)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdfBytes)
}
