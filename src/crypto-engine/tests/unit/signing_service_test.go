package unit_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/services"
)

// MockDocumentRepository implements ports.DocumentRepositoryPort for unit testing.
type MockDocumentRepository struct {
	mu               sync.RWMutex
	Certificates     map[string]*domain.CertificateEntity
	SignedDocuments  map[string]*domain.SignedDocumentEntity
	VerificationLogs []*domain.VerificationLogEntity
	ApiKeys          map[string]*domain.ApiKeyCacheItem
	ApiKeyLastUsed   map[string]time.Time
	ApiKeyUsageCalls map[string]int
}

func NewMockDocumentRepository() *MockDocumentRepository {
	return &MockDocumentRepository{
		Certificates:     make(map[string]*domain.CertificateEntity),
		SignedDocuments:  make(map[string]*domain.SignedDocumentEntity),
		ApiKeys:          make(map[string]*domain.ApiKeyCacheItem),
		ApiKeyLastUsed:   make(map[string]time.Time),
		ApiKeyUsageCalls: make(map[string]int),
	}
}

func (m *MockDocumentRepository) GetActiveCertificate(ctx context.Context, userId string, certId *string) (*domain.CertificateEntity, error) {
	if certId != nil && *certId != "" {
		if cert, ok := m.Certificates[*certId]; ok {
			return cert, nil
		}
		return nil, domain.ErrCertNotFound
	}
	var fallback *domain.CertificateEntity
	for _, cert := range m.Certificates {
		if cert.UserID == userId && cert.Status == "ACTIVE" && (cert.NeverExpires || cert.ExpiresAt.After(time.Now().UTC())) {
			if cert.IsDefault {
				return cert, nil
			}
			if fallback == nil {
				fallback = cert
			}
		}
	}
	if fallback != nil {
		return fallback, nil
	}
	return nil, domain.ErrCertNotFound
}

func (m *MockDocumentRepository) GetCertificateById(ctx context.Context, certId string) (*domain.CertificateEntity, error) {
	if cert, ok := m.Certificates[certId]; ok {
		return cert, nil
	}
	return nil, domain.ErrCertNotFound
}

func (m *MockDocumentRepository) SaveSignedDocument(ctx context.Context, doc *domain.SignedDocumentEntity) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.SignedDocuments[doc.DocumentCode] = doc
	return nil
}

func (m *MockDocumentRepository) GetSignedDocumentByCode(ctx context.Context, code string) (*domain.SignedDocumentEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if doc, ok := m.SignedDocuments[code]; ok {
		return doc, nil
	}
	return nil, domain.ErrDocumentNotFound
}

func (m *MockDocumentRepository) GetSignedDocumentByID(ctx context.Context, id string) (*domain.SignedDocumentEntity, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, doc := range m.SignedDocuments {
		if doc.ID == id {
			return doc, nil
		}
	}
	return nil, domain.ErrDocumentNotFound
}

func (m *MockDocumentRepository) UpdateDocumentStoragePath(ctx context.Context, docId, storagePath string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, doc := range m.SignedDocuments {
		if doc.ID == docId {
			pathCopy := storagePath
			doc.StoragePath = &pathCopy
			return nil
		}
	}
	return domain.ErrDocumentNotFound
}

func (m *MockDocumentRepository) SaveVerificationLog(ctx context.Context, log *domain.VerificationLogEntity) error {
	m.VerificationLogs = append(m.VerificationLogs, log)
	return nil
}

func (m *MockDocumentRepository) IncrementVerifyCount(ctx context.Context, docId string, isUnique bool, isTampered bool) error {
	for _, doc := range m.SignedDocuments {
		if doc.ID == docId {
			doc.TotalVerifyCount++
			if isUnique {
				doc.UniqueVerifyCount++
			}
			if isTampered {
				doc.TamperedAlertCount++
			}
			return nil
		}
	}
	return nil
}

func (m *MockDocumentRepository) GetApiKeyBySecretHash(ctx context.Context, secretHash string) (*domain.ApiKeyCacheItem, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if item, ok := m.ApiKeys[secretHash]; ok {
		return item, nil
	}
	return nil, nil
}

func (m *MockDocumentRepository) UpdateApiKeyLastUsedAt(ctx context.Context, apiKeyId string, usedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ApiKeyUsageCalls[apiKeyId]++
	if prev, ok := m.ApiKeyLastUsed[apiKeyId]; !ok || usedAt.After(prev) {
		m.ApiKeyLastUsed[apiKeyId] = usedAt
	}
	return nil
}

// MockPdfCryptoPort implements ports.PdfCryptoPort.
type MockPdfCryptoPort struct {
	SignedBytesToReturn []byte
	HashToReturn        string
	LastQrUrl           string
	LastAppearance      domain.SigningAppearanceConfig
	ShouldFail          bool
}

func (m *MockPdfCryptoPort) SignPdfPades(pdfBytes []byte, privKey any, certDER []byte, docCode string, qrUrl string, reason, location string, appearance domain.SigningAppearanceConfig) ([]byte, string, error) {
	m.LastQrUrl = qrUrl
	m.LastAppearance = appearance
	if m.ShouldFail {
		return nil, "", domain.ErrSigningFailed
	}
	res := append(pdfBytes, []byte("\n%%EOF_SIGNED")...)
	return res, "dummy-signed-hash-1234", nil
}

func (m *MockPdfCryptoPort) VerifyPdfPades(pdfBytes []byte) (*domain.PdfSignatureData, error) {
	if m.ShouldFail {
		return nil, domain.ErrUnknownSignature
	}
	return &domain.PdfSignatureData{
		DocumentCode:     "DOC-2026-TEST01",
		SignerSubject:    "Test Signer",
		SigningTime:      time.Now().UTC(),
		ContentDigest:    []byte("dummy-digest"),
		IsSignatureValid: true,
	}, nil
}

// MockJwsCryptoPort implements ports.JwsCryptoPort.
type MockJwsCryptoPort struct{}

func (m *MockJwsCryptoPort) SignJws(payload []byte, privKey any, algo domain.KeyAlgorithm, docCode string) (string, error) {
	return "dummy.header.payload.signature", nil
}

func (m *MockJwsCryptoPort) VerifyJws(jwsString string, pubKey any) (*domain.JwsSignatureData, error) {
	return &domain.JwsSignatureData{
		DocumentCode:     "DOC-2026-TEST01",
		Algorithm:        "RS256",
		Payload:          []byte(`{"test":"data"}`),
		PayloadDigest:    []byte("dummy-payload-digest"),
		IsSignatureValid: true,
	}, nil
}

// Helper: generate test self-signed RSA certificate & private key PEM
func generateTestCertAndKey(t *testing.T) (string, string) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	template := x509.Certificate{
		SerialNumber: big.NewInt(1001),
		Subject:      pkix.Name{CommonName: "Unit Test Signer"},
		NotBefore:    time.Now().Add(-1 * time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privKey.PublicKey, privKey)
	require.NoError(t, err)

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	privKeyDER := x509.MarshalPKCS1PrivateKey(privKey)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: privKeyDER})

	return string(certPEM), string(keyPEM)
}

func TestSigningService_SignPdf_Success(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	mockVault := newMockVaultKeyStore()
	mockRepo := NewMockDocumentRepository()
	mockPdf := &MockPdfCryptoPort{}
	mockJws := &MockJwsCryptoPort{}

	const userId = "test-user-001"
	const certId = "cert-001"
	vaultPath := "quicksign/users/" + userId + "/keys/" + certId

	_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))

	mockRepo.Certificates[certId] = &domain.CertificateEntity{
		ID:           certId,
		UserID:       userId,
		SubjectName:  "Unit Test Signer",
		SerialNumber: "1001",
		Algorithm:    domain.AlgorithmRSA2048,
		PublicKeyPEM: certPEM,
		VaultKeyPath: vaultPath,
		Status:       "ACTIVE",
		ExpiresAt:    time.Now().Add(24 * time.Hour),
	}

	svc, err := services.NewSigningService(mockVault, mockRepo, mockPdf, mockJws, "http://localhost:3000")
	require.NoError(t, err)

	input := domain.SignPdfInput{
		FileContent:   []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"),
		FileName:      "contract.pdf",
		UserID:        userId,
		CertificateID: certId,
		Reason:        "Unit Test Approval",
		Location:      "Hanoi",
	}

	output, err := svc.SignPdf(context.Background(), input)
	require.NoError(t, err)
	assert.NotEmpty(t, output.DocumentCode)
	assert.Contains(t, output.DocumentCode, "DOC-")
	assert.NotEmpty(t, output.FileHash)
	assert.True(t, len(output.SignedBytes) > len(input.FileContent))

	// Verify persistence in repository
	doc, err := mockRepo.GetSignedDocumentByCode(context.Background(), output.DocumentCode)
	require.NoError(t, err)
	assert.Equal(t, input.FileName, doc.DocumentName)
	assert.Equal(t, domain.DocumentTypePdf, doc.DocType)
}

func TestSigningService_SignPdf_RevokedCert_ReturnsError(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	mockVault := newMockVaultKeyStore()
	mockRepo := NewMockDocumentRepository()

	const userId = "test-user-revoked"
	const certId = "cert-revoked"
	vaultPath := "quicksign/users/" + userId + "/keys/" + certId

	_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))

	revokedAt := time.Now().Add(-10 * time.Minute)
	mockRepo.Certificates[certId] = &domain.CertificateEntity{
		ID:           certId,
		UserID:       userId,
		SubjectName:  "Revoked Signer",
		PublicKeyPEM: certPEM,
		VaultKeyPath: vaultPath,
		Status:       "REVOKED",
		ExpiresAt:    time.Now().Add(24 * time.Hour),
		RevokedAt:    &revokedAt,
	}

	svc, err := services.NewSigningService(mockVault, mockRepo, &MockPdfCryptoPort{}, &MockJwsCryptoPort{}, "http://localhost")
	require.NoError(t, err)

	input := domain.SignPdfInput{
		FileContent:   []byte("%PDF-1.5 test"),
		FileName:      "doc.pdf",
		UserID:        userId,
		CertificateID: certId,
	}

	_, err = svc.SignPdf(context.Background(), input)
	assert.ErrorIs(t, err, domain.ErrCertRevoked)
}

func TestHasPdfMagicHeader_AllowsOffsetWithin1024Bytes(t *testing.T) {
	assert.True(t, domain.HasPdfMagicHeader([]byte("%PDF-1.7\n")))
	assert.True(t, domain.HasPdfMagicHeader([]byte("\xEF\xBB\xBF  \n%PDF-1.5\n")))
	assert.False(t, domain.HasPdfMagicHeader([]byte("<html>not a pdf</html>")))
}

type mockS3Storage struct {
	mu           sync.RWMutex
	objects      map[string][]byte
	readErr      error
	deleteErrors map[string]error
}

func newMockS3Storage() *mockS3Storage {
	return &mockS3Storage{
		objects:      make(map[string][]byte),
		deleteErrors: make(map[string]error),
	}
}

func (s *mockS3Storage) SaveSignedDocument(_ context.Context, userId, docCode string, content []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := "quicksign/signed/" + userId + "/" + docCode + ".pdf"
	copied := make([]byte, len(content))
	copy(copied, content)
	s.objects[key] = copied
	return key, nil
}

func (s *mockS3Storage) ReadSignedDocument(_ context.Context, storagePath string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.readErr != nil {
		return nil, s.readErr
	}
	data, ok := s.objects[storagePath]
	if !ok {
		return nil, domain.ErrDocumentNotFound
	}
	return data, nil
}

func (s *mockS3Storage) DeleteSignedDocument(_ context.Context, storagePath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err, exists := s.deleteErrors[storagePath]; exists {
		return err
	}
	delete(s.objects, storagePath)
	return nil
}

func TestSigningService_SignPdf_AsyncS3UploadUpdatesStoragePath(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	mockVault := newMockVaultKeyStore()
	mockRepo := NewMockDocumentRepository()
	mockStorage := newMockS3Storage()

	const userId = "user-s3-async"
	const certId = "cert-s3-001"
	vaultPath := "quicksign/users/" + userId + "/keys/" + certId
	_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))

	mockRepo.Certificates[certId] = &domain.CertificateEntity{
		ID:           certId,
		UserID:       userId,
		SubjectName:  "S3 Signer",
		PublicKeyPEM: certPEM,
		VaultKeyPath: vaultPath,
		Status:       "ACTIVE",
		ExpiresAt:    time.Now().Add(24 * time.Hour),
	}

	svc, err := services.NewSigningService(mockVault, mockRepo, &MockPdfCryptoPort{}, &MockJwsCryptoPort{}, "http://localhost")
	require.NoError(t, err)
	svc.EnableStorage(mockStorage, 1)

	out, err := svc.SignPdf(context.Background(), domain.SignPdfInput{
		FileContent:   []byte("%PDF-1.7\nbody\n"),
		FileName:      "contract.pdf",
		UserID:        userId,
		CertificateID: certId,
	})
	require.NoError(t, err)
	require.NotNil(t, out)

	// Drain background worker pool so async upload completes deterministically
	svc.Close()

	savedDoc, err := mockRepo.GetSignedDocumentByCode(context.Background(), out.DocumentCode)
	require.NoError(t, err)
	require.NotNil(t, savedDoc.StoragePath)
	expectedKey := "quicksign/signed/" + userId + "/" + out.DocumentCode + ".pdf"
	assert.Equal(t, expectedKey, *savedDoc.StoragePath)

	storedBytes, err := mockStorage.ReadSignedDocument(context.Background(), expectedKey)
	require.NoError(t, err)
	assert.Equal(t, out.SignedBytes, storedBytes)
}

func TestSigningService_SignJson_Success(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	mockVault := newMockVaultKeyStore()
	mockRepo := NewMockDocumentRepository()

	const userId = "test-user-json"
	const certId = "cert-json"
	vaultPath := "quicksign/users/" + userId + "/keys/" + certId

	_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))

	mockRepo.Certificates[certId] = &domain.CertificateEntity{
		ID:           certId,
		UserID:       userId,
		SubjectName:  "JSON Signer",
		Algorithm:    domain.AlgorithmRSA2048,
		PublicKeyPEM: certPEM,
		VaultKeyPath: vaultPath,
		Status:       "ACTIVE",
		ExpiresAt:    time.Now().Add(24 * time.Hour),
	}

	svc, err := services.NewSigningService(mockVault, mockRepo, &MockPdfCryptoPort{}, &MockJwsCryptoPort{}, "http://localhost")
	require.NoError(t, err)

	input := domain.SignJsonInput{
		Payload:       []byte(`{"invoice":123,"total":500}`),
		UserID:        userId,
		CertificateID: certId,
	}

	output, err := svc.SignJson(context.Background(), input)
	require.NoError(t, err)
	assert.NotEmpty(t, output.JwsToken)
	assert.NotEmpty(t, output.DocumentCode)
}

func TestSigningService_DefaultCertificateAndApiKeyAuditAndNeverExpires(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	mockVault := newMockVaultKeyStore()
	mockRepo := NewMockDocumentRepository()

	const userId = "user-default-audit"
	const defaultCertId = "cert-default-never-expires"
	const secondaryCertId = "cert-secondary-active"
	const apiKeyId = "key-uuid-audit-001"

	_ = mockVault.StorePrivateKey(context.Background(), "vault/default", []byte(keyPEM))
	_ = mockVault.StorePrivateKey(context.Background(), "vault/secondary", []byte(keyPEM))

	mockRepo.Certificates[secondaryCertId] = &domain.CertificateEntity{
		ID:           secondaryCertId,
		UserID:       userId,
		SubjectName:  "Secondary Signer",
		Algorithm:    domain.AlgorithmRSA2048,
		PublicKeyPEM: certPEM,
		VaultKeyPath: "vault/secondary",
		Status:       "ACTIVE",
		IsDefault:    false,
		NeverExpires: false,
		ExpiresAt:    time.Now().Add(24 * time.Hour),
	}
	mockRepo.Certificates[defaultCertId] = &domain.CertificateEntity{
		ID:           defaultCertId,
		UserID:       userId,
		SubjectName:  "Default Never-Expiring Signer",
		Algorithm:    domain.AlgorithmRSA2048,
		PublicKeyPEM: certPEM,
		VaultKeyPath: "vault/default",
		Status:       "ACTIVE",
		IsDefault:    true,
		NeverExpires: true,
		ExpiresAt:    time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
	}

	svc, err := services.NewSigningService(mockVault, mockRepo, &MockPdfCryptoPort{}, &MockJwsCryptoPort{}, "http://localhost")
	require.NoError(t, err)

	keyID := apiKeyId
	out, err := svc.SignJson(context.Background(), domain.SignJsonInput{
		Payload:  []byte(`{"hello":"world"}`),
		UserID:   userId,
		ApiKeyID: &keyID,
	})
	require.NoError(t, err)

	savedDoc, err := mockRepo.GetSignedDocumentByCode(context.Background(), out.DocumentCode)
	require.NoError(t, err)
	assert.Equal(t, defaultCertId, savedDoc.CertificateID)
	require.NotNil(t, savedDoc.ApiKeyID)
	assert.Equal(t, apiKeyId, *savedDoc.ApiKeyID)
}

func TestSigningService_SignPdf_AppearanceMergePrecedence(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	mockVault := newMockVaultKeyStore()
	mockRepo := NewMockDocumentRepository()
	mockPdf := &MockPdfCryptoPort{}

	const userId = "user-appearance-merge"
	const certId = "cert-appearance-01"
	vaultPath := "quicksign/users/" + userId + "/keys/" + certId
	_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))

	certAppearance := domain.DefaultSigningAppearance()
	certAppearance.Mode = domain.AppearanceModeMargin
	certAppearance.Margin.Edge = domain.MarginEdgeTop

	mockRepo.Certificates[certId] = &domain.CertificateEntity{
		ID:                certId,
		UserID:            userId,
		SubjectName:       "Appearance Signer",
		Algorithm:         domain.AlgorithmRSA2048,
		PublicKeyPEM:      certPEM,
		VaultKeyPath:      vaultPath,
		Status:            "ACTIVE",
		IsDefault:         true,
		NeverExpires:      true,
		SigningAppearance: &certAppearance,
		ExpiresAt:         time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
	}

	svc, err := services.NewSigningService(mockVault, mockRepo, mockPdf, &MockJwsCryptoPort{}, "http://localhost")
	require.NoError(t, err)

	// 1. Without request override, certificate's appearance must be used
	_, err = svc.SignPdf(context.Background(), domain.SignPdfInput{
		FileContent: []byte("%PDF-1.7\nbody\n"),
		FileName:    "doc1.pdf",
		UserID:      userId,
	})
	require.NoError(t, err)
	assert.Equal(t, domain.AppearanceModeMargin, mockPdf.LastAppearance.Mode)
	assert.Equal(t, domain.MarginEdgeTop, mockPdf.LastAppearance.Margin.Edge)

	// 2. With request override, request's appearance must take precedence
	_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))
	override := domain.DefaultSigningAppearance()
	override.Mode = domain.AppearanceModeMargin
	override.Margin.Edge = domain.MarginEdgeRight
	_, err = svc.SignPdf(context.Background(), domain.SignPdfInput{
		FileContent: []byte("%PDF-1.7\nbody\n"),
		FileName:    "doc2.pdf",
		UserID:      userId,
		Appearance:  &override,
	})
	require.NoError(t, err)
	assert.Equal(t, domain.MarginEdgeRight, mockPdf.LastAppearance.Margin.Edge)
}

type flakyS3Storage struct {
	mu           sync.Mutex
	saveFailures int
	saveCalls    int
	deletedPaths []string
	savedObjects map[string][]byte
}

func newFlakyS3Storage(saveFailures int) *flakyS3Storage {
	return &flakyS3Storage{
		saveFailures: saveFailures,
		savedObjects: make(map[string][]byte),
	}
}

func (f *flakyS3Storage) SaveSignedDocument(_ context.Context, userId, docCode string, content []byte) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saveCalls++
	if f.saveCalls <= f.saveFailures {
		return "", errors.New("transient S3 503 error")
	}
	key := "quicksign/signed/" + userId + "/" + docCode + ".pdf"
	f.savedObjects[key] = append([]byte(nil), content...)
	return key, nil
}

func (f *flakyS3Storage) ReadSignedDocument(_ context.Context, storagePath string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if b, ok := f.savedObjects[storagePath]; ok {
		return b, nil
	}
	return nil, domain.ErrDocumentNotFound
}

func (f *flakyS3Storage) DeleteSignedDocument(_ context.Context, storagePath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedPaths = append(f.deletedPaths, storagePath)
	delete(f.savedObjects, storagePath)
	return nil
}

type failingStoragePathRepo struct {
	*MockDocumentRepository
}

func (r *failingStoragePathRepo) UpdateDocumentStoragePath(_ context.Context, _, _ string) error {
	return errors.New("db connection timeout")
}

func TestSigningService_S3UploadRetriesAndCompensatingDelete(t *testing.T) {
	certPEM, keyPEM := generateTestCertAndKey(t)
	const userId = "user-s3-retry"
	const certId = "cert-s3-retry"
	vaultPath := "quicksign/users/" + userId + "/keys/" + certId

	t.Run("retries transient S3 failures and succeeds on 3rd attempt", func(t *testing.T) {
		mockVault := newMockVaultKeyStore()
		_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))
		mockRepo := NewMockDocumentRepository()
		mockRepo.Certificates[certId] = &domain.CertificateEntity{
			ID:           certId,
			UserID:       userId,
			SubjectName:  "Retry Signer",
			Algorithm:    domain.AlgorithmRSA2048,
			PublicKeyPEM: certPEM,
			VaultKeyPath: vaultPath,
			Status:       "ACTIVE",
			IsDefault:    true,
			NeverExpires: true,
		}

		s3 := newFlakyS3Storage(2) // fail twice, succeed on 3rd attempt
		svc, err := services.NewSigningService(mockVault, mockRepo, &MockPdfCryptoPort{}, &MockJwsCryptoPort{}, "http://localhost")
		require.NoError(t, err)
		svc.SetUploadRetryBackoffs([]time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})
		svc.EnableStorage(s3, 1)

		out, err := svc.SignPdf(context.Background(), domain.SignPdfInput{
			FileContent: []byte("%PDF-1.7\nbody\n"),
			FileName:    "retry.pdf",
			UserID:      userId,
		})
		require.NoError(t, err)
		svc.Close()

		s3.mu.Lock()
		assert.Equal(t, 3, s3.saveCalls)
		assert.Empty(t, s3.deletedPaths)
		s3.mu.Unlock()

		doc, err := mockRepo.GetSignedDocumentByCode(context.Background(), out.DocumentCode)
		require.NoError(t, err)
		require.NotNil(t, doc.StoragePath)
		assert.Contains(t, *doc.StoragePath, out.DocumentCode)
	})

	t.Run("deletes S3 object when UpdateDocumentStoragePath fails all retries", func(t *testing.T) {
		mockVault := newMockVaultKeyStore()
		_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))
		baseRepo := NewMockDocumentRepository()
		baseRepo.Certificates[certId] = &domain.CertificateEntity{
			ID:           certId,
			UserID:       userId,
			SubjectName:  "Compensate Signer",
			Algorithm:    domain.AlgorithmRSA2048,
			PublicKeyPEM: certPEM,
			VaultKeyPath: vaultPath,
			Status:       "ACTIVE",
			IsDefault:    true,
			NeverExpires: true,
		}
		failingRepo := &failingStoragePathRepo{MockDocumentRepository: baseRepo}

		s3 := newFlakyS3Storage(0)
		svc, err := services.NewSigningService(mockVault, failingRepo, &MockPdfCryptoPort{}, &MockJwsCryptoPort{}, "http://localhost")
		require.NoError(t, err)
		svc.SetUploadRetryBackoffs([]time.Duration{time.Millisecond, time.Millisecond, time.Millisecond})
		svc.EnableStorage(s3, 1)

		out, err := svc.SignPdf(context.Background(), domain.SignPdfInput{
			FileContent: []byte("%PDF-1.7\nbody\n"),
			FileName:    "orphan.pdf",
			UserID:      userId,
		})
		require.NoError(t, err)
		svc.Close()

		s3.mu.Lock()
		require.Len(t, s3.deletedPaths, 1)
		assert.Contains(t, s3.deletedPaths[0], out.DocumentCode)
		assert.Empty(t, s3.savedObjects)
		s3.mu.Unlock()
	})

	t.Run("Close concurrently with SignPdf never panics on closed uploadQueue", func(t *testing.T) {
		mockVault := newMockVaultKeyStore()
		_ = mockVault.StorePrivateKey(context.Background(), vaultPath, []byte(keyPEM))
		baseRepo := NewMockDocumentRepository()
		baseRepo.Certificates[certId] = &domain.CertificateEntity{
			ID:           certId,
			UserID:       userId,
			SubjectName:  "Concurrent Signer",
			Algorithm:    domain.AlgorithmRSA2048,
			PublicKeyPEM: certPEM,
			VaultKeyPath: vaultPath,
			Status:       "ACTIVE",
			IsDefault:    true,
			NeverExpires: true,
		}

		s3 := newFlakyS3Storage(0)
		svc, err := services.NewSigningService(mockVault, baseRepo, &MockPdfCryptoPort{}, &MockJwsCryptoPort{}, "http://localhost")
		require.NoError(t, err)
		svc.EnableStorage(s3, 2)

		var wg sync.WaitGroup
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = svc.SignPdf(context.Background(), domain.SignPdfInput{
					FileContent: []byte("%PDF-1.7\nbody\n"),
					FileName:    "concurrent.pdf",
					UserID:      userId,
				})
			}()
		}

		time.Sleep(5 * time.Millisecond)
		assert.NotPanics(t, func() {
			svc.Close()
		})
		wg.Wait()
	})
}
