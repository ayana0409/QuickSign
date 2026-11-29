package unit_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"quicksign/crypto-engine/internal/adapters/outbound/redis"
	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
	"quicksign/crypto-engine/internal/core/services"
)

// MockAuthCacheAdapter implements ports.AuthCachePort for testing.
type MockAuthCacheAdapter struct {
	Cache map[string]*domain.ApiKeyCacheItem
}

func NewMockAuthCacheAdapter() *MockAuthCacheAdapter {
	return &MockAuthCacheAdapter{
		Cache: make(map[string]*domain.ApiKeyCacheItem),
	}
}

func (m *MockAuthCacheAdapter) GetApiKey(ctx context.Context, secretHash string) (*domain.ApiKeyCacheItem, error) {
	if item, ok := m.Cache[secretHash]; ok {
		return item, nil
	}
	return nil, nil
}

func (m *MockAuthCacheAdapter) SetApiKey(ctx context.Context, secretHash string, item *domain.ApiKeyCacheItem, ttl time.Duration) error {
	m.Cache[secretHash] = item
	return nil
}

func (m *MockAuthCacheAdapter) CheckAndRecordVerifyRateLimit(ctx context.Context, docCode, ip string) (bool, error) {
	return true, nil
}

func TestVerificationService_VerifyByCode_SecurityIllusionWarning(t *testing.T) {
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()
	mockPdf := &MockPdfCryptoPort{}
	mockJws := &MockJwsCryptoPort{}

	const docCode = "DOC-2026-QRTEST"
	const certId = "cert-qr-001"

	mockRepo.Certificates[certId] = &domain.CertificateEntity{
		ID:           certId,
		SubjectName:  "Official Company Issuer",
		NeverExpires: true,
	}

	mockRepo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
		ID:            "doc-uuid-001",
		DocumentCode:  docCode,
		DocumentName:  "Invoice.pdf",
		CertificateID: certId,
		SignedHash:    "dummy-signed-hash-1234",
		CreatedAt:     time.Now().UTC(),
	}

	svc, err := services.NewVerificationService(mockRepo, mockCache, mockPdf, mockJws)
	require.NoError(t, err)

	// Act: QR Code lookup
	result, err := svc.VerifyByCode(context.Background(), docCode, "127.0.0.1", "Mobile Scanner/1.0")
	require.NoError(t, err)

	// Assert: ADR 0001 §6 - Must return CODE_EXISTS_UNVERIFIED_CONTENT with warning and RevocationChecked=true
	assert.True(t, result.IsValid)
	assert.Equal(t, domain.StatusCodeExistsUnverified, result.ValidationStatus)
	assert.Equal(t, docCode, result.DocumentCode)
	assert.NotEmpty(t, result.VerificationWarning)
	assert.True(t, result.RevocationChecked)

	// Assert audit log was recorded
	assert.Equal(t, 1, len(mockRepo.VerificationLogs))
	assert.Equal(t, "WEB_CODE", mockRepo.VerificationLogs[0].VerificationMethod)
	assert.True(t, mockRepo.VerificationLogs[0].IsValid)
	assert.Equal(t, domain.StatusCodeExistsUnverified, mockRepo.VerificationLogs[0].ValidationStatus)
}

func TestVerificationService_VerifyByCode_LtvCertificateEvaluation(t *testing.T) {
	signingTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	beforeSigning := signingTime.Add(-2 * time.Hour)
	afterSigning := signingTime.Add(2 * time.Hour)

	tests := []struct {
		name              string
		cert              *domain.CertificateEntity
		expectedValid     bool
		expectedStatus    domain.ValidationStatus
		expectedRevCheck  bool
		expectWarningText bool
	}{
		{
			name: "revoked before signing time returns CERT_REVOKED",
			cert: &domain.CertificateEntity{
				ID:              "cert-rev-before",
				SubjectName:     "Compromised Signer",
				NeverExpires:    true,
				InvalidatedFrom: &beforeSigning,
			},
			expectedValid:     false,
			expectedStatus:    domain.StatusCertRevoked,
			expectedRevCheck:  true,
			expectWarningText: false,
		},
		{
			name: "revoked after signing time remains valid under LTV",
			cert: &domain.CertificateEntity{
				ID:              "cert-rev-after",
				SubjectName:     "Rotated Signer",
				NeverExpires:    true,
				InvalidatedFrom: &afterSigning,
			},
			expectedValid:     true,
			expectedStatus:    domain.StatusCodeExistsUnverified,
			expectedRevCheck:  true,
			expectWarningText: true,
		},
		{
			name: "expired before signing time returns CERT_EXPIRED_AT_SIGNING",
			cert: &domain.CertificateEntity{
				ID:           "cert-exp-before",
				SubjectName:  "Expired Signer",
				NeverExpires: false,
				ExpiresAt:    beforeSigning,
			},
			expectedValid:     false,
			expectedStatus:    domain.StatusCertExpiredAtSigning,
			expectedRevCheck:  true,
			expectWarningText: false,
		},
		{
			name:              "missing certificate keeps RevocationChecked false",
			cert:              nil,
			expectedValid:     true,
			expectedStatus:    domain.StatusCodeExistsUnverified,
			expectedRevCheck:  false,
			expectWarningText: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			mockRepo := NewMockDocumentRepository()
			mockCache := NewMockAuthCacheAdapter()

			certId := "missing-cert-id"
			if tc.cert != nil {
				certId = tc.cert.ID
				mockRepo.Certificates[certId] = tc.cert
			}

			const docCode = "DOC-2026-LTV01"
			mockRepo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
				ID:            "doc-ltv-001",
				DocumentCode:  docCode,
				DocumentName:  "Contract.pdf",
				CertificateID: certId,
				SignedHash:    "hash-ltv-123",
				CreatedAt:     signingTime,
			}

			svc, err := services.NewVerificationService(mockRepo, mockCache, &MockPdfCryptoPort{}, &MockJwsCryptoPort{})
			require.NoError(t, err)

			result, err := svc.VerifyByCode(context.Background(), docCode, "10.0.0.1", "TestAgent")
			require.NoError(t, err)

			assert.Equal(t, tc.expectedValid, result.IsValid)
			assert.Equal(t, tc.expectedStatus, result.ValidationStatus)
			assert.Equal(t, tc.expectedRevCheck, result.RevocationChecked)
			if tc.expectWarningText {
				assert.NotEmpty(t, result.VerificationWarning)
			} else {
				assert.Empty(t, result.VerificationWarning)
			}

			require.Len(t, mockRepo.VerificationLogs, 1)
			assert.Equal(t, tc.expectedValid, mockRepo.VerificationLogs[0].IsValid)
			assert.Equal(t, tc.expectedStatus, mockRepo.VerificationLogs[0].ValidationStatus)
		})
	}
}

func TestVerificationService_VerifyByCode_NotFound(t *testing.T) {
	mockRepo := NewMockDocumentRepository()
	mockCache := NewMockAuthCacheAdapter()

	svc, err := services.NewVerificationService(mockRepo, mockCache, &MockPdfCryptoPort{}, &MockJwsCryptoPort{})
	require.NoError(t, err)

	_, err = svc.VerifyByCode(context.Background(), "DOC-NON-EXISTENT", "127.0.0.1", "Browser")
	assert.ErrorIs(t, err, domain.ErrDocumentNotFound)
}

type stubPdfCryptoPort struct {
	MockPdfCryptoPort
	verifyRes *domain.PdfSignatureData
	verifyErr error
}

func (s *stubPdfCryptoPort) VerifyPdfPades(_ []byte) (*domain.PdfSignatureData, error) {
	return s.verifyRes, s.verifyErr
}

type stubJwsCryptoPort struct {
	MockJwsCryptoPort
	onVerify func(jwsString string, pubKey any) (*domain.JwsSignatureData, error)
}

func (s *stubJwsCryptoPort) VerifyJws(jwsString string, pubKey any) (*domain.JwsSignatureData, error) {
	if s.onVerify != nil {
		return s.onVerify(jwsString, pubKey)
	}
	return s.MockJwsCryptoPort.VerifyJws(jwsString, pubKey)
}

func TestVerificationService_NilAndTypedNilAuthCache_DoesNotPanic(t *testing.T) {
	var typedNilRedis *redis.RedisAuthCacheAdapter
	caches := []ports.AuthCachePort{nil, typedNilRedis}

	for _, cache := range caches {
		mockRepo := NewMockDocumentRepository()
		const docCode = "DOC-2026-NILCACHE"
		mockRepo.Certificates["cert-nil-01"] = &domain.CertificateEntity{
			ID:           "cert-nil-01",
			SubjectName:  "Fallback Signer",
			NeverExpires: true,
		}
		mockRepo.SignedDocuments[docCode] = &domain.SignedDocumentEntity{
			ID:            "doc-nil-01",
			DocumentCode:  docCode,
			DocumentName:  "Doc.pdf",
			CertificateID: "cert-nil-01",
			SignedHash:    "hash-nil",
			CreatedAt:     time.Now().UTC(),
		}

		svc, err := services.NewVerificationService(mockRepo, cache, &MockPdfCryptoPort{}, &MockJwsCryptoPort{})
		require.NoError(t, err)

		res, err := svc.VerifyByCode(context.Background(), docCode, "127.0.0.1", "Agent")
		require.NoError(t, err)
		assert.True(t, res.IsValid)
		assert.Equal(t, domain.StatusCodeExistsUnverified, res.ValidationStatus)
	}
}

func TestVerificationService_VerifyPdf_UsesDocCreatedAtAndBoundaryInclusive(t *testing.T) {
	docCreatedAt := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	digest := []byte("pdf-signed-digest")
	digestHex := hex.EncodeToString(digest)

	t.Run("zero SigningTime from PDF still detects revoked certificate via doc.CreatedAt", func(t *testing.T) {
		mockRepo := NewMockDocumentRepository()
		revokedAt := docCreatedAt.Add(-1 * time.Hour)
		mockRepo.Certificates["cert-1"] = &domain.CertificateEntity{
			ID:              "cert-1",
			SubjectName:     "Signer",
			NeverExpires:    true,
			InvalidatedFrom: &revokedAt,
		}
		mockRepo.SignedDocuments["DOC-2026-ZERO"] = &domain.SignedDocumentEntity{
			ID:            "doc-zero",
			DocumentCode:  "DOC-2026-ZERO",
			DocumentName:  "zero.pdf",
			CertificateID: "cert-1",
			SignedHash:    digestHex,
			CreatedAt:     docCreatedAt,
		}

		pdfPort := &stubPdfCryptoPort{
			verifyRes: &domain.PdfSignatureData{
				DocumentCode:     "DOC-2026-ZERO",
				SignerSubject:    "Signer",
				SigningTime:      time.Time{}, // zero time from parser
				ContentDigest:    digest,
				IsSignatureValid: true,
			},
		}

		svc, err := services.NewVerificationService(mockRepo, nil, pdfPort, &MockJwsCryptoPort{})
		require.NoError(t, err)

		res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{
			FileBytes: []byte("%PDF-1.7 valid"),
		})
		require.NoError(t, err)
		assert.False(t, res.IsValid)
		assert.Equal(t, domain.StatusCertRevoked, res.ValidationStatus)
		require.NotNil(t, res.SigningTime)
		assert.True(t, res.SigningTime.Equal(docCreatedAt))
	})

	t.Run("exact equality doc.CreatedAt == InvalidatedFrom or ExpiresAt rejects signature", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			cert     *domain.CertificateEntity
			expected domain.ValidationStatus
		}{
			{
				name: "revoked at exact doc.CreatedAt",
				cert: &domain.CertificateEntity{
					ID:              "cert-eq-rev",
					SubjectName:     "Signer",
					NeverExpires:    true,
					InvalidatedFrom: &docCreatedAt,
				},
				expected: domain.StatusCertRevoked,
			},
			{
				name: "expired at exact doc.CreatedAt",
				cert: &domain.CertificateEntity{
					ID:           "cert-eq-exp",
					SubjectName:  "Signer",
					NeverExpires: false,
					ExpiresAt:    docCreatedAt,
				},
				expected: domain.StatusCertExpiredAtSigning,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				mockRepo := NewMockDocumentRepository()
				mockRepo.Certificates[tc.cert.ID] = tc.cert
				mockRepo.SignedDocuments["DOC-2026-EQ"] = &domain.SignedDocumentEntity{
					ID:            "doc-eq",
					DocumentCode:  "DOC-2026-EQ",
					DocumentName:  "eq.pdf",
					CertificateID: tc.cert.ID,
					SignedHash:    digestHex,
					CreatedAt:     docCreatedAt,
				}
				pdfPort := &stubPdfCryptoPort{
					verifyRes: &domain.PdfSignatureData{
						DocumentCode:     "DOC-2026-EQ",
						SignerSubject:    "Signer",
						SigningTime:      docCreatedAt.Add(-10 * time.Minute),
						ContentDigest:    digest,
						IsSignatureValid: true,
					},
				}

				svc, err := services.NewVerificationService(mockRepo, nil, pdfPort, &MockJwsCryptoPort{})
				require.NoError(t, err)

				res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: []byte("%PDF-1.7 eq")})
				require.NoError(t, err)
				assert.False(t, res.IsValid)
				assert.Equal(t, tc.expected, res.ValidationStatus)
			})
		}
	})

	t.Run("invalid PDF records full SHA-256 hex as SubmittedHash", func(t *testing.T) {
		mockRepo := NewMockDocumentRepository()
		pdfPort := &stubPdfCryptoPort{verifyErr: domain.ErrUnknownSignature}
		svc, err := services.NewVerificationService(mockRepo, nil, pdfPort, &MockJwsCryptoPort{})
		require.NoError(t, err)

		payload := []byte("%PDF-1.7 corrupted stream without signature")
		expectedSum := sha256.Sum256(payload)

		res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: payload})
		require.NoError(t, err)
		assert.Equal(t, domain.StatusUnknownSignature, res.ValidationStatus)
		require.Len(t, mockRepo.VerificationLogs, 1)
		assert.Equal(t, hex.EncodeToString(expectedSum[:]), mockRepo.VerificationLogs[0].SubmittedHash)
		assert.Len(t, mockRepo.VerificationLogs[0].SubmittedHash, 64)
	})
}

func TestVerificationService_VerifyJws_AuditLogsAndSubmittedHash(t *testing.T) {
	certPEM, _ := generateTestCertAndKey(t)

	t.Run("logs every early UNKNOWN_SIGNATURE branch with valid SubmittedHash", func(t *testing.T) {
		payloadDigest := []byte("jws-payload-digest")
		payloadDigestHex := hex.EncodeToString(payloadDigest)

		// 1. Malformed JWS (not 3 segments)
		{
			mockRepo := NewMockDocumentRepository()
			svc, err := services.NewVerificationService(mockRepo, nil, &MockPdfCryptoPort{}, &MockJwsCryptoPort{})
			require.NoError(t, err)
			raw := []byte("not-a-jws")
			sum := sha256.Sum256(raw)

			res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: raw})
			require.NoError(t, err)
			assert.Equal(t, domain.StatusUnknownSignature, res.ValidationStatus)
			require.Len(t, mockRepo.VerificationLogs, 1)
			assert.Nil(t, mockRepo.VerificationLogs[0].SignedDocumentID)
			assert.Equal(t, hex.EncodeToString(sum[:]), mockRepo.VerificationLogs[0].SubmittedHash)
		}

		// 2. Missing JTI / document code
		{
			mockRepo := NewMockDocumentRepository()
			jwsPort := &stubJwsCryptoPort{
				onVerify: func(_ string, _ any) (*domain.JwsSignatureData, error) {
					return &domain.JwsSignatureData{DocumentCode: "", PayloadDigest: payloadDigest}, nil
				},
			}
			svc, err := services.NewVerificationService(mockRepo, nil, &MockPdfCryptoPort{}, jwsPort)
			require.NoError(t, err)

			res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: []byte("a.b.c")})
			require.NoError(t, err)
			assert.Equal(t, domain.StatusUnknownSignature, res.ValidationStatus)
			require.Len(t, mockRepo.VerificationLogs, 1)
			assert.Nil(t, mockRepo.VerificationLogs[0].SignedDocumentID)
			assert.Equal(t, payloadDigestHex, mockRepo.VerificationLogs[0].SubmittedHash)
		}

		// 3. Document not found in repository
		{
			mockRepo := NewMockDocumentRepository()
			jwsPort := &stubJwsCryptoPort{
				onVerify: func(_ string, _ any) (*domain.JwsSignatureData, error) {
					return &domain.JwsSignatureData{DocumentCode: "DOC-MISSING", PayloadDigest: payloadDigest}, nil
				},
			}
			svc, err := services.NewVerificationService(mockRepo, nil, &MockPdfCryptoPort{}, jwsPort)
			require.NoError(t, err)

			res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: []byte("a.b.c")})
			require.NoError(t, err)
			assert.Equal(t, domain.StatusUnknownSignature, res.ValidationStatus)
			require.Len(t, mockRepo.VerificationLogs, 1)
			assert.Nil(t, mockRepo.VerificationLogs[0].SignedDocumentID)
			assert.Equal(t, payloadDigestHex, mockRepo.VerificationLogs[0].SubmittedHash)
		}

		// 4. Certificate not found -> attaches SignedDocumentID
		{
			mockRepo := NewMockDocumentRepository()
			mockRepo.SignedDocuments["DOC-NOCERT"] = &domain.SignedDocumentEntity{
				ID:            "doc-nocert-id",
				DocumentCode:  "DOC-NOCERT",
				CertificateID: "missing-cert",
			}
			jwsPort := &stubJwsCryptoPort{
				onVerify: func(_ string, _ any) (*domain.JwsSignatureData, error) {
					return &domain.JwsSignatureData{DocumentCode: "DOC-NOCERT", PayloadDigest: payloadDigest}, nil
				},
			}
			svc, err := services.NewVerificationService(mockRepo, nil, &MockPdfCryptoPort{}, jwsPort)
			require.NoError(t, err)

			res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: []byte("a.b.c")})
			require.NoError(t, err)
			assert.Equal(t, domain.StatusUnknownSignature, res.ValidationStatus)
			require.Len(t, mockRepo.VerificationLogs, 1)
			require.NotNil(t, mockRepo.VerificationLogs[0].SignedDocumentID)
			assert.Equal(t, "doc-nocert-id", *mockRepo.VerificationLogs[0].SignedDocumentID)
			assert.Equal(t, payloadDigestHex, mockRepo.VerificationLogs[0].SubmittedHash)
		}

		// 5. Invalid PEM -> attaches SignedDocumentID
		{
			mockRepo := NewMockDocumentRepository()
			mockRepo.Certificates["cert-badpem"] = &domain.CertificateEntity{
				ID:           "cert-badpem",
				PublicKeyPEM: "NOT_A_VALID_PEM",
			}
			mockRepo.SignedDocuments["DOC-BADPEM"] = &domain.SignedDocumentEntity{
				ID:            "doc-badpem-id",
				DocumentCode:  "DOC-BADPEM",
				CertificateID: "cert-badpem",
			}
			jwsPort := &stubJwsCryptoPort{
				onVerify: func(_ string, _ any) (*domain.JwsSignatureData, error) {
					return &domain.JwsSignatureData{DocumentCode: "DOC-BADPEM", PayloadDigest: payloadDigest}, nil
				},
			}
			svc, err := services.NewVerificationService(mockRepo, nil, &MockPdfCryptoPort{}, jwsPort)
			require.NoError(t, err)

			res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: []byte("a.b.c")})
			require.NoError(t, err)
			assert.Equal(t, domain.StatusUnknownSignature, res.ValidationStatus)
			require.Len(t, mockRepo.VerificationLogs, 1)
			require.NotNil(t, mockRepo.VerificationLogs[0].SignedDocumentID)
			assert.Equal(t, "doc-badpem-id", *mockRepo.VerificationLogs[0].SignedDocumentID)
		}
	})

	t.Run("tampered JWS with nil verifiedData uses initial PayloadDigest instead of empty SHA-256", func(t *testing.T) {
		mockRepo := NewMockDocumentRepository()
		payloadDigest := []byte("actual-jws-payload-digest")
		payloadDigestHex := hex.EncodeToString(payloadDigest)

		mockRepo.Certificates["cert-jws"] = &domain.CertificateEntity{
			ID:           "cert-jws",
			SubjectName:  "JWS Signer",
			PublicKeyPEM: certPEM,
			NeverExpires: true,
		}
		mockRepo.SignedDocuments["DOC-JWS-NIL"] = &domain.SignedDocumentEntity{
			ID:            "doc-jws-nil",
			DocumentCode:  "DOC-JWS-NIL",
			DocumentName:  "payload.json",
			CertificateID: "cert-jws",
			OriginalHash:  payloadDigestHex,
			CreatedAt:     time.Now().UTC(),
		}

		jwsPort := &stubJwsCryptoPort{
			onVerify: func(_ string, pubKey any) (*domain.JwsSignatureData, error) {
				if pubKey == nil {
					return &domain.JwsSignatureData{DocumentCode: "DOC-JWS-NIL", PayloadDigest: payloadDigest}, nil
				}
				return nil, errors.New("signature verification failed")
			},
		}

		svc, err := services.NewVerificationService(mockRepo, nil, &MockPdfCryptoPort{}, jwsPort)
		require.NoError(t, err)

		res, err := svc.VerifyFile(context.Background(), domain.VerifyFileInput{FileBytes: []byte("hdr.pay.sig")})
		require.NoError(t, err)
		assert.False(t, res.IsValid)
		assert.Equal(t, domain.StatusTamperedContent, res.ValidationStatus)
		assert.Equal(t, payloadDigestHex, res.Sha256Hash)
		require.Len(t, mockRepo.VerificationLogs, 1)
		assert.Equal(t, payloadDigestHex, mockRepo.VerificationLogs[0].SubmittedHash)
	})
}
