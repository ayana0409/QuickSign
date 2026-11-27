package pdf_pades_test

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"quicksign/crypto-engine/internal/adapters/outbound/pdf_pades"
	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/tests/fixtures"
)

func createTestSigningIdentity(t *testing.T, commonName string) (*rsa.PrivateKey, []byte) {
	t.Helper()
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	template := x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: commonName, Organization: []string{"QuickSign"}},
		NotBefore:    time.Now().Add(-1 * time.Hour),
		NotAfter:     time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageClientAuth,
			x509.ExtKeyUsageEmailProtection,
		},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &privKey.PublicKey, privKey)
	require.NoError(t, err)
	return privKey, certDER
}

func TestPadesPdfAdapter_SignAndVerify(t *testing.T) {
	pdfBytes := fixtures.SamplePDF
	require.NotEmpty(t, pdfBytes)

	privKey, certDER := createTestSigningIdentity(t, "Công ty Cổ phần QuickSign Việt Nam")
	adapter := pdf_pades.NewPadesPdfAdapter()

	docCode := "DOC-2026-TESTPDF1"
	qrUrl := "http://localhost:3000/verify/" + docCode

	signedPdf, sha256Hex, err := adapter.SignPdfPades(
		pdfBytes,
		privKey,
		certDER,
		docCode,
		qrUrl,
		"Phê duyệt hợp đồng",
		"Hà Nội, Việt Nam",
		domain.DefaultSigningAppearance(),
	)
	require.NoError(t, err)
	assert.NotEmpty(t, signedPdf)
	assert.NotEmpty(t, sha256Hex)
	assert.Greater(t, len(signedPdf), len(pdfBytes))
	assert.True(t, bytes.Contains(signedPdf, []byte(qrUrl)), "Signed PDF must contain embedded URI verification link")

	// Verify the signed PDF
	sigData, err := adapter.VerifyPdfPades(signedPdf)
	require.NoError(t, err)
	require.NotNil(t, sigData)
	assert.True(t, sigData.IsSignatureValid)
	assert.Equal(t, docCode, sigData.DocumentCode)
	assert.Equal(t, "Công ty Cổ phần QuickSign Việt Nam", sigData.SignerSubject)
}

func TestPadesPdfAdapter_VerifyInvalidPdf(t *testing.T) {
	adapter := pdf_pades.NewPadesPdfAdapter()
	_, err := adapter.VerifyPdfPades([]byte("not a valid pdf"))
	assert.Error(t, err)
}

func TestPadesPdfAdapter_SignPdfWithLeadingNewline(t *testing.T) {
	pdfWithLeadingNewline := append([]byte("\n"), fixtures.SamplePDF...)
	privKey, certDER := createTestSigningIdentity(t, "QuickSign Offset Test")

	adapter := pdf_pades.NewPadesPdfAdapter()
	signedPdf, _, err := adapter.SignPdfPades(
		pdfWithLeadingNewline,
		privKey,
		certDER,
		"DOC-2026-OFFSET01",
		"http://localhost/verify/DOC-2026-OFFSET01",
		"Test",
		"VN",
		domain.DefaultSigningAppearance(),
	)
	require.NoError(t, err)
	assert.NotEmpty(t, signedPdf)

	sigData, err := adapter.VerifyPdfPades(signedPdf)
	require.NoError(t, err)
	assert.True(t, sigData.IsSignatureValid)
}

func TestPadesPdfAdapter_MarginMode_AllFourEdgesAndScopes_WithTamperCheck(t *testing.T) {
	privKey, certDER := createTestSigningIdentity(t, "Nguyễn Văn Ký Số")
	adapter := pdf_pades.NewPadesPdfAdapter()

	edges := []domain.MarginEdgeType{
		domain.MarginEdgeBottom,
		domain.MarginEdgeTop,
		domain.MarginEdgeLeft,
		domain.MarginEdgeRight,
	}

	for _, edge := range edges {
		t.Run(string(edge), func(t *testing.T) {
			cfg := domain.DefaultSigningAppearance()
			cfg.Mode = domain.AppearanceModeMargin
			cfg.Margin = &domain.MarginPlacement{
				Edge:      edge,
				OffsetPt:  14,
				PageScope: domain.PageScopeAllPages,
				ShowQr:    edge == domain.MarginEdgeBottom,
			}
			cfg.IncludeVerifyLink = true

			docCode := "DOC-2026-M" + string(edge)
			qrUrl := "https://quicksign.local/verify/" + docCode

			signedPdf, _, err := adapter.SignPdfPades(
				fixtures.SamplePDF,
				privKey,
				certDER,
				docCode,
				qrUrl,
				"Approved",
				"Hanoi",
				cfg,
			)
			require.NoError(t, err)
			assert.True(t, bytes.Contains(signedPdf, []byte(qrUrl)), "Margin stamp must embed clickable URI link")

			sigData, err := adapter.VerifyPdfPades(signedPdf)
			require.NoError(t, err)
			assert.True(t, sigData.IsSignatureValid, "PAdES signature must remain valid after pdfcpu stage 1 stamping")
			assert.Equal(t, docCode, sigData.DocumentCode)

			// Security tamper check: mutating 1 byte of the embedded URI link must break PAdES verification
			tampered := make([]byte, len(signedPdf))
			copy(tampered, signedPdf)
			idx := bytes.Index(tampered, []byte("https://quicksign.local/verify/"))
			require.Greater(t, idx, 0, "Expected URI bytes in signed PDF")
			tampered[idx+8] = 'X' // mutate 'q' -> 'X' inside /ByteRange

			tamperedSig, verifyErr := adapter.VerifyPdfPades(tampered)
			if verifyErr == nil {
				assert.False(t, tamperedSig.IsSignatureValid, "Tampered URI link must invalidate PAdES signature")
			}
		})
	}
}

func TestPadesPdfAdapter_CoordinateMode_ClampingNearPageBoundary(t *testing.T) {
	privKey, certDER := createTestSigningIdentity(t, "Boundary Clamp Signer")
	adapter := pdf_pades.NewPadesPdfAdapter()

	cfg := domain.DefaultSigningAppearance()
	cfg.Mode = domain.AppearanceModeCoordinate
	cfg.Coordinate = &domain.CoordinatePlacement{
		PageTarget: "LAST",
		XRatio:     0.99, // near right edge -> must clamp safely inside page
		YRatio:     0.99, // near top edge -> must clamp safely inside page
		WidthPt:    240,
		HeightPt:   70,
	}

	signedPdf, _, err := adapter.SignPdfPades(
		fixtures.SamplePDF,
		privKey,
		certDER,
		"DOC-2026-CLAMP01",
		"https://quicksign.local/verify/DOC-2026-CLAMP01",
		"Boundary test",
		"VN",
		cfg,
	)
	require.NoError(t, err)

	sigData, err := adapter.VerifyPdfPades(signedPdf)
	require.NoError(t, err)
	assert.True(t, sigData.IsSignatureValid)
}

func TestPadesPdfAdapter_CoordinateMode_ReSigningPdfWithExistingAnnotation(t *testing.T) {
	privKey, certDER := createTestSigningIdentity(t, "ReSign Test User")
	adapter := pdf_pades.NewPadesPdfAdapter()
	cfg := domain.DefaultSigningAppearance()

	// First signing attaches a clickable verify link annotation
	firstSigned, _, err := adapter.SignPdfPades(
		fixtures.SamplePDF,
		privKey,
		certDER,
		"DOC-2026-FIRST01",
		"https://quicksign.local/verify/DOC-2026-FIRST01",
		"First Sign",
		"VN",
		cfg,
	)
	require.NoError(t, err)

	// Re-signing the already-annotated PDF must succeed without "duplicate annotation with id:pdfcpu"
	secondSigned, _, err := adapter.SignPdfPades(
		firstSigned,
		privKey,
		certDER,
		"DOC-2026-SECOND2",
		"https://quicksign.local/verify/DOC-2026-SECOND2",
		"Second Sign",
		"VN",
		cfg,
	)
	require.NoError(t, err)
	assert.True(t, bytes.Contains(secondSigned, []byte("https://quicksign.local/verify/DOC-2026-SECOND2")))
}
