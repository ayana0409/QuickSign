package http

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
)

const (
	// defaultPendingUploadWindow defines how long after signing a missing S3 storage_path
	// is treated as an in-flight background upload (503 Retry-After) instead of 404.
	defaultPendingUploadWindow = 60 * time.Second
)

var documentCodePattern = regexp.MustCompile(`^DOC-\d{4}-[A-F0-9]{8}$`)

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
//
//	@Summary      Download a signed document by UUID
//	@Description  Streams a previously signed PDF (from S3 storage) or JWS token for the authenticated owner.
//	@Tags         Documents
//	@Produce      application/pdf,application/jose
//	@Param        id   path      string  true  "Signed document UUID"
//	@Success      200  {file}    binary         "Signed PDF or JWS payload"
//	@Header       200  {string}  X-Document-Id    "Signed document UUID"
//	@Header       200  {string}  X-Document-Code  "Document tracking code (DOC-YYYY-XXXXXXXX)"
//	@Failure      400  {object}  ErrorResponse  "Invalid document UUID format"
//	@Failure      401  {object}  ErrorResponse  "Authentication required"
//	@Failure      403  {object}  ErrorResponse  "Forbidden access or insufficient API key scope"
//	@Failure      404  {object}  ErrorResponse  "Signed document not found"
//	@Failure      503  {object}  ErrorResponse  "Storage sync pending or S3 service unavailable"
//	@Security     BearerAuth
//	@Security     ApiKeyAuth
//	@Router       /api/v1/documents/{id}/download [get]
func (h *DocumentHandler) HandleDownloadDocument(w http.ResponseWriter, r *http.Request) {
	userId, _ := r.Context().Value(UserIDContextKey).(string)
	if strings.TrimSpace(userId) == "" {
		WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing user context.", nil)
		return
	}

	docId := strings.TrimSpace(r.PathValue("id"))
	if _, err := uuid.Parse(docId); err != nil {
		WriteError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid document ID format; expected a valid UUID.", nil)
		return
	}

	doc, err := h.repoPort.GetSignedDocumentByID(r.Context(), docId)
	if err != nil {
		h.mapRepositoryError(w, err)
		return
	}

	h.serveSignedDocument(w, r, userId, doc)
}

// HandleDownloadDocumentByCode processes GET /api/v1/documents/code/{documentCode}/download.
//
//	@Summary      Download a signed document by document code
//	@Description  Streams a previously signed PDF (from S3 storage) or JWS token using its tracking code.
//	@Tags         Documents
//	@Produce      application/pdf,application/jose
//	@Param        documentCode  path      string  true  "Document tracking code (e.g. DOC-2026-A1B2C3D4)"
//	@Success      200           {file}    binary         "Signed PDF or JWS payload"
//	@Header       200           {string}  X-Document-Id    "Signed document UUID"
//	@Header       200           {string}  X-Document-Code  "Document tracking code (DOC-YYYY-XXXXXXXX)"
//	@Failure      400           {object}  ErrorResponse  "Invalid document code format"
//	@Failure      401           {object}  ErrorResponse  "Authentication required"
//	@Failure      403           {object}  ErrorResponse  "Forbidden access or insufficient API key scope"
//	@Failure      404           {object}  ErrorResponse  "Signed document not found"
//	@Failure      503           {object}  ErrorResponse  "Storage sync pending or S3 service unavailable"
//	@Security     BearerAuth
//	@Security     ApiKeyAuth
//	@Router       /api/v1/documents/code/{documentCode}/download [get]
func (h *DocumentHandler) HandleDownloadDocumentByCode(w http.ResponseWriter, r *http.Request) {
	userId, _ := r.Context().Value(UserIDContextKey).(string)
	if strings.TrimSpace(userId) == "" {
		WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Missing user context.", nil)
		return
	}

	docCode := strings.ToUpper(strings.TrimSpace(r.PathValue("documentCode")))
	if !documentCodePattern.MatchString(docCode) {
		WriteError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "Invalid document code format; expected DOC-YYYY-XXXXXXXX.", nil)
		return
	}

	doc, err := h.repoPort.GetSignedDocumentByCode(r.Context(), docCode)
	if err != nil {
		h.mapRepositoryError(w, err)
		return
	}

	h.serveSignedDocument(w, r, userId, doc)
}

func (h *DocumentHandler) mapRepositoryError(w http.ResponseWriter, err error) {
	if errors.Is(err, domain.ErrDocumentNotFound) {
		WriteError(w, http.StatusNotFound, "DOCUMENT_NOT_FOUND", "Signed document not found.", nil)
		return
	}
	WriteError(w, http.StatusInternalServerError, "DATABASE_ERROR", "Failed to load document metadata.", nil)
}

func (h *DocumentHandler) serveSignedDocument(w http.ResponseWriter, r *http.Request, userId string, doc *domain.SignedDocumentEntity) {
	if doc.UserID != userId {
		WriteError(w, http.StatusForbidden, "FORBIDDEN_ACCESS", "You do not have permission to download this document.", nil)
		return
	}

	if doc.DocType == domain.DocumentTypeJson {
		setDocumentDownloadHeaders(w, doc, "application/jose; charset=utf-8",
			buildAttachmentContentDisposition(doc.DocumentCode, doc.DocumentCode, "", ".jws"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(doc.SignatureValue))
		return
	}

	if h.storagePort == nil {
		WriteError(w, http.StatusNotFound, "DOCUMENT_NOT_FOUND", "Signed PDF file is not available in S3 storage.", nil)
		return
	}

	if doc.StoragePath == nil || strings.TrimSpace(*doc.StoragePath) == "" {
		// Because S3 uploads run asynchronously after /sign/pdf returns, give callers a short retryable window.
		if !doc.CreatedAt.IsZero() && time.Since(doc.CreatedAt) <= defaultPendingUploadWindow {
			w.Header().Set("Retry-After", "2")
			WriteError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE",
				"Signed PDF is still syncing to storage. Please retry shortly.",
				map[string]any{
					"retryAfterSeconds": 2,
					"reason":            "storage_sync_pending",
				})
			return
		}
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

	setDocumentDownloadHeaders(w, doc, "application/pdf",
		buildAttachmentContentDisposition(doc.DocumentName, doc.DocumentCode, "_signed", ".pdf"))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdfBytes)
}

func setDocumentDownloadHeaders(w http.ResponseWriter, doc *domain.SignedDocumentEntity, contentType, contentDisposition string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", contentDisposition)
	w.Header().Set("X-Document-Id", doc.ID)
	w.Header().Set("X-Document-Code", doc.DocumentCode)
	// Prevent shared proxies or browsers from caching sensitive signed invoices.
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}
