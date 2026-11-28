package unit_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"quicksign/crypto-engine/internal/core/domain"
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
