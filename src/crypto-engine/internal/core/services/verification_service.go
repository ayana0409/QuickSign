package services

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"strings"
	"time"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
)

// VerificationService implements ports.DocumentVerificationUseCase.
type VerificationService struct {
	repoPort      ports.DocumentRepositoryPort
	authCachePort ports.AuthCachePort
	pdfPort       ports.PdfCryptoPort
	jwsPort       ports.JwsCryptoPort
}

// NewVerificationService constructs a new VerificationService instance.
func NewVerificationService(
	repoPort ports.DocumentRepositoryPort,
	authCachePort ports.AuthCachePort,
	pdfPort ports.PdfCryptoPort,
	jwsPort ports.JwsCryptoPort,
) (*VerificationService, error) {
	if repoPort == nil {
		return nil, errors.New("repoPort cannot be nil")
	}
	if pdfPort == nil {
		return nil, errors.New("pdfPort cannot be nil")
	}
	if jwsPort == nil {
		return nil, errors.New("jwsPort cannot be nil")
	}

	return &VerificationService{
		repoPort:      repoPort,
		authCachePort: authCachePort,
		pdfPort:       pdfPort,
		jwsPort:       jwsPort,
	}, nil
}

// VerifyFile verifies the cryptographic signature of an uploaded PDF or JWS token.
func (s *VerificationService) VerifyFile(ctx context.Context, input domain.VerifyFileInput) (*domain.VerifyResult, error) {
	if len(input.FileBytes) == 0 {
		return nil, domain.ErrEmptyVerifyPayload
	}

	method := "WEB_UPLOAD"
	if input.ApiKeyID != nil && *input.ApiKeyID != "" {
		method = "API"
	}

	// Detect if input is PDF or JWS
	isPdf := domain.HasPdfMagicHeader(input.FileBytes)

	if isPdf {
		return s.verifyPdf(ctx, input, method)
	}
	return s.verifyJws(ctx, input, method)
}

func (s *VerificationService) verifyPdf(ctx context.Context, input domain.VerifyFileInput, method string) (*domain.VerifyResult, error) {
	sigData, err := s.pdfPort.VerifyPdfPades(input.FileBytes)
	if err != nil {
		// Log failed attempt with full SHA-256 of the uploaded stream
		s.recordUnknownVerificationLog(ctx, nil, sha256Hex(input.FileBytes), method, input)

		return &domain.VerifyResult{
			IsValid:           false,
			ValidationStatus:  domain.StatusUnknownSignature,
			RevocationChecked: false,
		}, nil
	}

	currentHashHex := hex.EncodeToString(sigData.ContentDigest)

	// Lookup document by document_code embedded in signature contact
	doc, err := s.repoPort.GetSignedDocumentByCode(ctx, sigData.DocumentCode)
	if err != nil {
		// If code not in database, it's an unrecognized or external signature
		s.recordUnknownVerificationLog(ctx, nil, currentHashHex, method, input)

		var signingTimePtr *time.Time
		if !sigData.SigningTime.IsZero() {
			signingTimePtr = &sigData.SigningTime
		}

		return &domain.VerifyResult{
			IsValid:          false,
			ValidationStatus: domain.StatusUnknownSignature,
			DocumentCode:     sigData.DocumentCode,
			SignerSubject:    sigData.SignerSubject,
			SigningTime:      signingTimePtr,
			Sha256Hash:       currentHashHex,
		}, nil
	}

	// Check integrity: compare current signed hash against stored original signed_hash
	isTampered := !sigData.IsSignatureValid || currentHashHex != doc.SignedHash
	var valStatus domain.ValidationStatus
	var isValid bool

	if isTampered {
		valStatus = domain.StatusTamperedContent
		isValid = false
	} else {
		// Signature is mathematically valid. Evaluate certificate LTV status against trusted server doc.CreatedAt.
		cert, certErr := s.repoPort.GetCertificateById(ctx, doc.CertificateID)
		if certErr != nil {
			valStatus = domain.StatusUnknownSignature
			isValid = false
		} else {
			valStatus, isValid = evaluateCertificateAtSigning(cert, doc.CreatedAt)
		}
	}

	// Anti-spam and unique verification check
	isUnique := true
	if s.authCachePort != nil {
		isUnique, _ = s.authCachePort.CheckAndRecordVerifyRateLimit(ctx, doc.DocumentCode, input.VerifierIP)
	}

	// Atomically increment verify counters
	_ = s.repoPort.IncrementVerifyCount(ctx, doc.ID, isUnique, isTampered)

	// Save verification log
	_ = s.repoPort.SaveVerificationLog(ctx, &domain.VerificationLogEntity{
		SignedDocumentID:   &doc.ID,
		SubmittedHash:      currentHashHex,
		VerificationMethod: method,
		ApiKeyID:           input.ApiKeyID,
		VerifierIP:         input.VerifierIP,
		UserAgent:          &input.UserAgent,
		IsValid:            isValid,
		ValidationStatus:   valStatus,
		VerifiedAt:         time.Now().UTC(),
	})

	return &domain.VerifyResult{
		IsValid:           isValid,
		ValidationStatus:  valStatus,
		DocumentCode:      doc.DocumentCode,
		DocumentName:      doc.DocumentName,
		SignerSubject:     sigData.SignerSubject,
		SigningTime:       &doc.CreatedAt,
		Sha256Hash:        currentHashHex,
		RevocationChecked: true,
	}, nil
}

func (s *VerificationService) verifyJws(ctx context.Context, input domain.VerifyFileInput, method string) (*domain.VerifyResult, error) {
	jwsStr := strings.TrimSpace(string(input.FileBytes))
	parts := strings.Split(jwsStr, ".")
	if len(parts) != 3 {
		s.recordUnknownVerificationLog(ctx, nil, sha256Hex(input.FileBytes), method, input)
		return &domain.VerifyResult{
			IsValid:          false,
			ValidationStatus: domain.StatusUnknownSignature,
		}, nil
	}

	// Preliminary decode of JWS to read document code from JTI
	initialData, err := s.jwsPort.VerifyJws(jwsStr, nil)
	if initialData == nil || initialData.DocumentCode == "" {
		submittedHash := sha256Hex(input.FileBytes)
		if initialData != nil && len(initialData.PayloadDigest) > 0 {
			submittedHash = hex.EncodeToString(initialData.PayloadDigest)
		}
		s.recordUnknownVerificationLog(ctx, nil, submittedHash, method, input)
		return &domain.VerifyResult{
			IsValid:          false,
			ValidationStatus: domain.StatusUnknownSignature,
		}, nil
	}

	initialHash := sha256Hex(input.FileBytes)
	if len(initialData.PayloadDigest) > 0 {
		initialHash = hex.EncodeToString(initialData.PayloadDigest)
	}

	doc, err := s.repoPort.GetSignedDocumentByCode(ctx, initialData.DocumentCode)
	if err != nil {
		s.recordUnknownVerificationLog(ctx, nil, initialHash, method, input)
		return &domain.VerifyResult{
			IsValid:          false,
			ValidationStatus: domain.StatusUnknownSignature,
		}, nil
	}

	cert, err := s.repoPort.GetCertificateById(ctx, doc.CertificateID)
	if err != nil {
		s.recordUnknownVerificationLog(ctx, &doc.ID, initialHash, method, input)
		return &domain.VerifyResult{
			IsValid:          false,
			ValidationStatus: domain.StatusUnknownSignature,
		}, nil
	}

	pubKey, err := parsePublicKeyPem(cert.PublicKeyPEM)
	if err != nil {
		s.recordUnknownVerificationLog(ctx, &doc.ID, initialHash, method, input)
		return &domain.VerifyResult{
			IsValid:          false,
			ValidationStatus: domain.StatusUnknownSignature,
		}, nil
	}

	verifiedData, err := s.jwsPort.VerifyJws(jwsStr, pubKey)
	isTampered := err != nil || verifiedData == nil || !verifiedData.IsSignatureValid

	payloadHashHex := initialHash
	if verifiedData != nil && len(verifiedData.PayloadDigest) > 0 {
		payloadHashHex = hex.EncodeToString(verifiedData.PayloadDigest)
		if payloadHashHex != doc.OriginalHash {
			isTampered = true
		}
	}

	var valStatus domain.ValidationStatus
	var isValid bool

	if isTampered {
		valStatus = domain.StatusTamperedContent
		isValid = false
	} else {
		valStatus, isValid = evaluateCertificateAtSigning(cert, doc.CreatedAt)
	}

	isUnique := true
	if s.authCachePort != nil {
		isUnique, _ = s.authCachePort.CheckAndRecordVerifyRateLimit(ctx, doc.DocumentCode, input.VerifierIP)
	}

	_ = s.repoPort.IncrementVerifyCount(ctx, doc.ID, isUnique, isTampered)
	_ = s.repoPort.SaveVerificationLog(ctx, &domain.VerificationLogEntity{
		SignedDocumentID:   &doc.ID,
		SubmittedHash:      payloadHashHex,
		VerificationMethod: method,
		ApiKeyID:           input.ApiKeyID,
		VerifierIP:         input.VerifierIP,
		UserAgent:          &input.UserAgent,
		IsValid:            isValid,
		ValidationStatus:   valStatus,
		VerifiedAt:         time.Now().UTC(),
	})

	return &domain.VerifyResult{
		IsValid:           isValid,
		ValidationStatus:  valStatus,
		DocumentCode:      doc.DocumentCode,
		DocumentName:      doc.DocumentName,
		SignerSubject:     cert.SubjectName,
		SigningTime:       &doc.CreatedAt,
		Sha256Hash:        payloadHashHex,
		RevocationChecked: true,
	}, nil
}

// VerifyByCode performs a public QR code lookup while enforcing Long-Term Validation (LTV)
// certificate checks and preventing Security Illusion (ADR 0001 §6).
func (s *VerificationService) VerifyByCode(ctx context.Context, documentCode string, verifierIP string, userAgent string) (*domain.VerifyResult, error) {
	if strings.TrimSpace(documentCode) == "" {
		return nil, domain.ErrEmptyVerifyPayload
	}

	doc, err := s.repoPort.GetSignedDocumentByCode(ctx, documentCode)
	if err != nil {
		return nil, domain.ErrDocumentNotFound
	}

	signerSubject := "QuickSign Verified Signer"
	valStatus := domain.StatusCodeExistsUnverified
	isValid := true
	revocationChecked := false
	warning := "Mã tài liệu hợp lệ trên hệ thống. Vui lòng tải tệp gốc lên để xác minh nội dung chưa bị chỉnh sửa."

	cert, err := s.repoPort.GetCertificateById(ctx, doc.CertificateID)
	if err == nil && cert != nil {
		signerSubject = cert.SubjectName
		revocationChecked = true
		if status, ok := evaluateCertificateAtSigning(cert, doc.CreatedAt); !ok {
			valStatus = status
			isValid = false
			warning = ""
		}
	}

	// ADR 0001 §6: Record lookup and return LTV-evaluated status
	isUnique := true
	if s.authCachePort != nil {
		isUnique, _ = s.authCachePort.CheckAndRecordVerifyRateLimit(ctx, doc.DocumentCode, verifierIP)
	}

	_ = s.repoPort.IncrementVerifyCount(ctx, doc.ID, isUnique, false)
	_ = s.repoPort.SaveVerificationLog(ctx, &domain.VerificationLogEntity{
		SignedDocumentID:   &doc.ID,
		SubmittedHash:      doc.SignedHash,
		VerificationMethod: "WEB_CODE",
		VerifierIP:         verifierIP,
		UserAgent:          &userAgent,
		IsValid:            isValid,
		ValidationStatus:   valStatus,
		VerifiedAt:         time.Now().UTC(),
	})

	return &domain.VerifyResult{
		IsValid:             isValid,
		ValidationStatus:    valStatus,
		DocumentCode:        doc.DocumentCode,
		DocumentName:        doc.DocumentName,
		SignerSubject:       signerSubject,
		SigningTime:         &doc.CreatedAt,
		Sha256Hash:          doc.SignedHash,
		RevocationChecked:   revocationChecked,
		VerificationWarning: warning,
	}, nil
}

// evaluateCertificateAtSigning applies Long-Term Validation (LTV) rules: a signature is only
// invalidated when the signing time is at or after the revocation cut-off or certificate expiry.
func evaluateCertificateAtSigning(cert *domain.CertificateEntity, signingTime time.Time) (domain.ValidationStatus, bool) {
	if cert.InvalidatedFrom != nil && !signingTime.Before(*cert.InvalidatedFrom) {
		return domain.StatusCertRevoked, false
	}
	if !cert.NeverExpires && !signingTime.Before(cert.ExpiresAt) {
		return domain.StatusCertExpiredAtSigning, false
	}
	return domain.StatusValid, true
}

func (s *VerificationService) recordUnknownVerificationLog(
	ctx context.Context,
	signedDocID *string,
	submittedHash string,
	method string,
	input domain.VerifyFileInput,
) {
	_ = s.repoPort.SaveVerificationLog(ctx, &domain.VerificationLogEntity{
		SignedDocumentID:   signedDocID,
		SubmittedHash:      submittedHash,
		VerificationMethod: method,
		ApiKeyID:           input.ApiKeyID,
		VerifierIP:         input.VerifierIP,
		UserAgent:          &input.UserAgent,
		IsValid:            false,
		ValidationStatus:   domain.StatusUnknownSignature,
		VerifiedAt:         time.Now().UTC(),
	})
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func parsePublicKeyPem(pemStr string) (any, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, errors.New("failed to decode public key PEM block")
	}

	if cert, err := x509.ParseCertificate(block.Bytes); err == nil {
		return cert.PublicKey, nil
	}
	if pubKey, err := x509.ParsePKIXPublicKey(block.Bytes); err == nil {
		return pubKey, nil
	}
	return nil, errors.New("unable to parse public key from PEM")
}
