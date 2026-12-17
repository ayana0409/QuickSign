package services

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
	"quicksign/crypto-engine/pkg/memguard"
)

const (
	defaultUploadQueueSize   = 64
	defaultUploadEnqueueWait = 2 * time.Second
)

var defaultUploadRetryBackoffs = []time.Duration{
	500 * time.Millisecond,
	1500 * time.Millisecond,
	3000 * time.Millisecond,
}

type storageUploadTask struct {
	docID   string
	userID  string
	docCode string
	content []byte
}

// SigningService implements ports.DocumentSigningUseCase.
type SigningService struct {
	vaultPort    ports.VaultKeyStorePort
	repoPort     ports.DocumentRepositoryPort
	pdfPort      ports.PdfCryptoPort
	jwsPort      ports.JwsCryptoPort
	storagePort  ports.DocumentStoragePort
	webPortalURL string

	uploadQueue   chan storageUploadTask
	uploadMu      sync.RWMutex
	uploadClosed  bool
	uploadWg      sync.WaitGroup
	closeOnce     sync.Once
	retryBackoffs []time.Duration
}

// EnableStorage attaches an S3 storage adapter and starts a bounded background worker pool
// so S3 uploads never block the immediate HTTP PDF signing response.
func (s *SigningService) EnableStorage(storagePort ports.DocumentStoragePort, workerCount int) {
	if storagePort == nil {
		return
	}
	if workerCount <= 0 {
		workerCount = 4
	}

	s.storagePort = storagePort
	s.uploadQueue = make(chan storageUploadTask, defaultUploadQueueSize)

	for range workerCount {
		s.uploadWg.Add(1)
		go s.runUploadWorker()
	}
}

// SetUploadRetryBackoffs overrides the retry backoff schedule for deterministic unit testing.
func (s *SigningService) SetUploadRetryBackoffs(backoffs []time.Duration) {
	if len(backoffs) > 0 {
		s.retryBackoffs = append([]time.Duration(nil), backoffs...)
	}
}

// Close drains pending S3 upload tasks and waits for all background workers to exit cleanly.
func (s *SigningService) Close() {
	s.closeOnce.Do(func() {
		s.uploadMu.Lock()
		s.uploadClosed = true
		queue := s.uploadQueue
		s.uploadQueue = nil
		if queue != nil {
			close(queue)
		}
		s.uploadMu.Unlock()

		if queue != nil {
			s.uploadWg.Wait()
		}
	})
}

func (s *SigningService) enqueueUploadTask(task storageUploadTask) {
	s.uploadMu.RLock()
	defer s.uploadMu.RUnlock()

	if s.uploadClosed || s.storagePort == nil || s.uploadQueue == nil {
		return
	}

	timer := time.NewTimer(defaultUploadEnqueueWait)
	defer timer.Stop()

	select {
	case s.uploadQueue <- task:
	case <-timer.C:
		log.Printf("[ERROR] S3 upload queue saturated after %s; skipping persistence for docId=%s docCode=%s",
			defaultUploadEnqueueWait, task.docID, task.docCode)
	}
}

func (s *SigningService) runUploadWorker() {
	defer s.uploadWg.Done()
	backoffs := s.retryBackoffs
	if len(backoffs) == 0 {
		backoffs = defaultUploadRetryBackoffs
	}

	for task := range s.uploadQueue {
		var objectKey string
		uploadErr := executeWithRetry(backoffs, func() error {
			uploadCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			key, err := s.storagePort.SaveSignedDocument(uploadCtx, task.userID, task.docCode, task.content)
			if err == nil {
				objectKey = key
			}
			return err
		})
		if uploadErr != nil {
			log.Printf("[ERROR] Background S3 upload failed permanently after retries for docId=%s docCode=%s: %v", task.docID, task.docCode, uploadErr)
			continue
		}

		dbErr := executeWithRetry(backoffs, func() error {
			dbCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return s.repoPort.UpdateDocumentStoragePath(dbCtx, task.docID, objectKey)
		})
		if dbErr != nil {
			// Best-effort compensating delete to prevent orphaned S3 objects when DB update fails permanently.
			compCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if delErr := s.storagePort.DeleteSignedDocument(compCtx, objectKey); delErr != nil {
				log.Printf("[ERROR] Failed to update storage_path AND failed compensating S3 delete for docId=%s docCode=%s objectKey=%s: dbErr=%v delErr=%v",
					task.docID, task.docCode, objectKey, dbErr, delErr)
			} else {
				log.Printf("[ERROR] Failed to update storage_path for docId=%s docCode=%s; rolled back S3 object=%s: %v",
					task.docID, task.docCode, objectKey, dbErr)
			}
			cancel()
		}
	}
}

func executeWithRetry(backoffs []time.Duration, op func() error) error {
	var lastErr error
	for attempt := 0; attempt <= len(backoffs); attempt++ {
		if err := op(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		if attempt < len(backoffs) {
			time.Sleep(backoffs[attempt])
		}
	}
	return lastErr
}

// NewSigningService constructs a new SigningService instance.
func NewSigningService(
	vaultPort ports.VaultKeyStorePort,
	repoPort ports.DocumentRepositoryPort,
	pdfPort ports.PdfCryptoPort,
	jwsPort ports.JwsCryptoPort,
	webPortalURL string,
) (*SigningService, error) {
	if vaultPort == nil {
		return nil, errors.New("vaultPort cannot be nil")
	}
	if repoPort == nil {
		return nil, errors.New("repoPort cannot be nil")
	}
	if pdfPort == nil {
		return nil, errors.New("pdfPort cannot be nil")
	}
	if jwsPort == nil {
		return nil, errors.New("jwsPort cannot be nil")
	}

	return &SigningService{
		vaultPort:     vaultPort,
		repoPort:      repoPort,
		pdfPort:       pdfPort,
		jwsPort:       jwsPort,
		webPortalURL:  strings.TrimRight(webPortalURL, "/"),
		retryBackoffs: append([]time.Duration(nil), defaultUploadRetryBackoffs...),
	}, nil
}

// SignPdf signs an uploaded PDF document using PAdES-BES standard with visual QR code and PKCS#9 attributes.
func (s *SigningService) SignPdf(ctx context.Context, input domain.SignPdfInput) (*domain.SignPdfOutput, error) {
	if err := input.Validate(); err != nil {
		return nil, err
	}

	// 1. Fetch active certificate for user
	var certIdPtr *string
	if strings.TrimSpace(input.CertificateID) != "" {
		certIdPtr = &input.CertificateID
	}

	cert, err := s.repoPort.GetActiveCertificate(ctx, input.UserID, certIdPtr)
	if err != nil {
		return nil, err
	}

	// Check certificate invariants
	if cert.Status != "ACTIVE" || (cert.RevokedAt != nil && !cert.RevokedAt.IsZero()) {
		return nil, domain.ErrCertRevoked
	}
	if !cert.NeverExpires && time.Now().UTC().After(cert.ExpiresAt) {
		return nil, domain.ErrCertExpired
	}

	// 2. Fetch Private Key from HashiCorp Vault
	privKeyPEM, err := s.vaultPort.GetPrivateKey(ctx, cert.VaultKeyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve signing key from vault: %w", err)
	}
	defer memguard.ZeroBytes(privKeyPEM)

	privKey, err := parsePrivateKey(privKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("failed to decode private key: %w", err)
	}
	defer memguard.ZeroPrivateKey(privKey)

	// Decode Certificate DER from PEM
	certDER, err := decodePemToDer(cert.PublicKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("failed to decode public certificate: %w", err)
	}

	// 3. Generate unique document_code: DOC-YYYY-XXXXXXXX
	docCode := generateDocumentCode()
	qrUrl := fmt.Sprintf("%s/verify/%s", s.webPortalURL, docCode)

	// Merge appearance config: Request Override > Certificate Default > System Default
	effectiveAppearance := domain.DefaultSigningAppearance()
	if cert.SigningAppearance != nil {
		effectiveAppearance = *cert.SigningAppearance
	}
	if input.Appearance != nil {
		effectiveAppearance = *input.Appearance
	}
	if err := effectiveAppearance.Validate(); err != nil {
		return nil, err
	}

	// 4. Perform 2-stage visual stamping + PAdES signing
	signedBytes, signedHash, err := s.pdfPort.SignPdfPades(
		input.FileContent,
		privKey,
		certDER,
		docCode,
		qrUrl,
		input.Reason,
		input.Location,
		effectiveAppearance,
	)
	if err != nil {
		return nil, fmt.Errorf("PAdES signing operation failed: %w", err)
	}

	// Calculate original file SHA-256
	origSum := sha256.Sum256(input.FileContent)
	origHash := hex.EncodeToString(origSum[:])

	// 5. Save signed document record to PostgreSQL
	now := time.Now().UTC()
	docEntity := &domain.SignedDocumentEntity{
		ID:             uuid.New().String(),
		UserID:         input.UserID,
		CertificateID:  cert.ID,
		ApiKeyID:       input.ApiKeyID,
		DocumentCode:   docCode,
		DocumentName:   input.FileName,
		DocType:        domain.DocumentTypePdf,
		OriginalHash:   origHash,
		SignedHash:     signedHash,
		SignatureValue: signedHash,
		CreatedAt:      now,
	}

	if err := s.repoPort.SaveSignedDocument(ctx, docEntity); err != nil {
		return nil, fmt.Errorf("failed to save signed document record: %w", err)
	}

	// Offload S3 upload to bounded background worker pool with short bounded wait so transient spikes don't drop files.
	if s.storagePort != nil {
		contentCopy := make([]byte, len(signedBytes))
		copy(contentCopy, signedBytes)
		s.enqueueUploadTask(storageUploadTask{
			docID:   docEntity.ID,
			userID:  input.UserID,
			docCode: docCode,
			content: contentCopy,
		})
	}

	return &domain.SignPdfOutput{
		DocumentID:     docEntity.ID,
		SignedBytes:    signedBytes,
		DocumentCode:   docCode,
		DocumentName:   input.FileName,
		FileHash:       signedHash,
		SignatureValue: signedHash,
		CreatedAt:      now,
	}, nil
}

// SignJson signs a JSON payload producing a standardized RFC 7515 JWS token.
func (s *SigningService) SignJson(ctx context.Context, input domain.SignJsonInput) (*domain.SignJsonOutput, error) {
	if err := input.Validate(); err != nil {
		return nil, err
	}

	var certIdPtr *string
	if strings.TrimSpace(input.CertificateID) != "" {
		certIdPtr = &input.CertificateID
	}

	cert, err := s.repoPort.GetActiveCertificate(ctx, input.UserID, certIdPtr)
	if err != nil {
		return nil, err
	}

	if cert.Status != "ACTIVE" || (cert.RevokedAt != nil && !cert.RevokedAt.IsZero()) {
		return nil, domain.ErrCertRevoked
	}
	if !cert.NeverExpires && time.Now().UTC().After(cert.ExpiresAt) {
		return nil, domain.ErrCertExpired
	}

	privKeyPEM, err := s.vaultPort.GetPrivateKey(ctx, cert.VaultKeyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to retrieve signing key from vault: %w", err)
	}
	defer memguard.ZeroBytes(privKeyPEM)

	privKey, err := parsePrivateKey(privKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("failed to decode private key: %w", err)
	}
	defer memguard.ZeroPrivateKey(privKey)

	docCode := generateDocumentCode()

	jwsToken, err := s.jwsPort.SignJws(input.Payload, privKey, cert.Algorithm, docCode)
	if err != nil {
		return nil, fmt.Errorf("JWS signing failed: %w", err)
	}

	payloadSum := sha256.Sum256(input.Payload)
	payloadHash := hex.EncodeToString(payloadSum[:])

	now := time.Now().UTC()
	docEntity := &domain.SignedDocumentEntity{
		ID:             uuid.New().String(),
		UserID:         input.UserID,
		CertificateID:  cert.ID,
		ApiKeyID:       input.ApiKeyID,
		DocumentCode:   docCode,
		DocumentName:   "payload.json",
		DocType:        domain.DocumentTypeJson,
		OriginalHash:   payloadHash,
		SignedHash:     payloadHash,
		SignatureValue: jwsToken,
		CreatedAt:      now,
	}

	if err := s.repoPort.SaveSignedDocument(ctx, docEntity); err != nil {
		return nil, fmt.Errorf("failed to persist signed document metadata: %w", err)
	}

	return &domain.SignJsonOutput{
		DocumentID:   docEntity.ID,
		JwsToken:     jwsToken,
		DocumentCode: docCode,
		PayloadHash:  payloadHash,
		CreatedAt:    now,
	}, nil
}

func generateDocumentCode() string {
	rawUUID := strings.ToUpper(strings.ReplaceAll(uuid.New().String(), "-", ""))
	return fmt.Sprintf("DOC-%s-%s", time.Now().UTC().Format("2006"), rawUUID[:8])
}

func parsePrivateKey(pemBytes []byte) (any, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("no PEM data found in private key")
	}

	// Try PKCS#8 first
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		switch k := key.(type) {
		case *rsa.PrivateKey, *ecdsa.PrivateKey:
			return k, nil
		default:
			return nil, fmt.Errorf("unsupported PKCS#8 key type %T", key)
		}
	}

	// Try PKCS#1 RSA
	if rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return rsaKey, nil
	}

	// Try EC private key
	if ecKey, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return ecKey, nil
	}

	return nil, errors.New("failed to parse private key as PKCS#8, PKCS#1, or SEC1")
}

func decodePemToDer(pemStr string) ([]byte, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, errors.New("failed to decode PEM block for certificate")
	}
	return block.Bytes, nil
}
