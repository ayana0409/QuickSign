package pdf_pades

import (
	"bytes"
	"crypto"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/digitorus/pdfsign"
	"github.com/skip2/go-qrcode"

	"quicksign/crypto-engine/internal/core/domain"
)

// PadesPdfAdapter implements ports.PdfCryptoPort using a 2-stage pipeline:
// Stage 1 (Pre-Sign Stamping via pdfcpu) embeds visual margin banners / URI link annotations,
// Stage 2 (PAdES-BES Signing via digitorus/pdfsign) cryptographically seals the entire PDF including /ByteRange.
type PadesPdfAdapter struct{}

// NewPadesPdfAdapter constructs a new PadesPdfAdapter.
func NewPadesPdfAdapter() *PadesPdfAdapter {
	return &PadesPdfAdapter{}
}

// SignPdfPades signs an existing PDF with detached CMS PKCS#7 signature using the configured SigningAppearanceConfig.
func (a *PadesPdfAdapter) SignPdfPades(
	pdfBytes []byte,
	privKey any,
	certDER []byte,
	docCode string,
	qrUrl string,
	reason, location string,
	appearance domain.SigningAppearanceConfig,
) ([]byte, string, error) {
	if len(pdfBytes) == 0 {
		return nil, "", domain.ErrEmptyFileContent
	}

	if err := appearance.Validate(); err != nil {
		return nil, "", err
	}

	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, "", fmt.Errorf("failed to parse certificate for PDF signing: %w", err)
	}

	signer, ok := privKey.(crypto.Signer)
	if !ok {
		return nil, "", fmt.Errorf("private key does not implement crypto.Signer interface (type: %T)", privKey)
	}

	// Normalize PDF stream if accidental leading whitespace/BOM precedes '%PDF-'
	workingPdf := trimLeadingBytesBeforePdfHeader(pdfBytes)

	// Inspect actual page dimensions (never cropping or altering original PDF page sizes)
	dims, err := inspectPageDimensions(workingPdf, appearance)
	if err != nil {
		return nil, "", fmt.Errorf("failed to inspect PDF page dimensions: %w", err)
	}
	lastPage := len(dims)
	if lastPage < 1 {
		lastPage = 1
	}

	// Pre-encode QR PNG once when needed (COORDINATE mode always renders QR; MARGIN mode only when showQr is true)
	var qrPNG []byte
	needQr := appearance.Mode == domain.AppearanceModeCoordinate || (appearance.Margin != nil && appearance.Margin.ShowQr)
	if needQr {
		qrPNG, err = qrcode.Encode(qrUrl, qrcode.Medium, 128)
		if err != nil {
			return nil, "", fmt.Errorf("failed to generate QR code image: %w", err)
		}
	}

	nowUTC := time.Now().UTC()
	signerDisplayName := extractSignerDisplayName(cert)

	// Stage 1: Pre-Sign Visual Stamping & Clickable URI Link Annotations (covered inside PAdES /ByteRange)
	if appearance.Mode == domain.AppearanceModeMargin {
		bannerText := fmt.Sprintf(
			"Digitally signed by %s | %s | %s",
			signerDisplayName,
			nowUTC.Format("2006-01-02 15:04 UTC"),
			docCode,
		)
		workingPdf, err = applyMarginStamping(workingPdf, dims, bannerText, qrPNG, qrUrl, appearance)
		if err != nil {
			return nil, "", fmt.Errorf("stage 1 margin stamping failed: %w", err)
		}
	} else {
		lastDim := dims[lastPage-1]
		coord := appearance.Coordinate
		if coord == nil {
			coord = domain.DefaultSigningAppearance().Coordinate
		}
		coordX, coordY, coordW, coordH := computeClampedCoordinateRect(lastDim.Width, lastDim.Height, *coord)

		workingPdf, err = applyCoordinateStamping(
			workingPdf,
			lastPage,
			coordX,
			coordY,
			coordW,
			coordH,
			signerDisplayName,
			nowUTC.Format("2006-01-02 15:04 UTC"),
			docCode,
			qrPNG,
			qrUrl,
			appearance.IncludeVerifyLink,
		)
		if err != nil {
			return nil, "", fmt.Errorf("stage 1 coordinate stamping failed: %w", err)
		}
	}

	// Stage 2: Cryptographic PAdES-BES Signing via digitorus/pdfsign (invisible widget so the
	// Stage 1 visual stamp and full-area clickable URI link are never obscured or intercepted).
	doc, err := openPdfWithHeaderOffsetFallback(workingPdf)
	if err != nil {
		return nil, "", fmt.Errorf("failed to parse PDF document structure for signing: %w", err)
	}

	signBuilder := doc.Sign(signer, cert)
	signBuilder.Reason(reason)
	signBuilder.Location(location)
	signBuilder.Contact(docCode)
	signBuilder.SignerName(signerDisplayName)
	signBuilder.Digest(crypto.SHA256)
	signBuilder.Page(lastPage)

	var output bytes.Buffer
	_, err = doc.Write(&output)
	if err != nil {
		return nil, "", fmt.Errorf("failed to write PAdES signed PDF: %w", err)
	}

	signedBytes := output.Bytes()
	hash := sha256.Sum256(signedBytes)
	fileHash := hex.EncodeToString(hash[:])

	return signedBytes, fileHash, nil
}

// VerifyPdfPades parses and validates the PAdES signature embedded in the PDF byte stream.
func (a *PadesPdfAdapter) VerifyPdfPades(pdfBytes []byte) (*domain.PdfSignatureData, error) {
	if len(pdfBytes) == 0 {
		return nil, domain.ErrEmptyVerifyPayload
	}

	doc, err := openPdfWithHeaderOffsetFallback(pdfBytes)
	if err != nil {
		return nil, fmt.Errorf("invalid PDF structure: %w", err)
	}

	// Execute signature verification
	verifyResults := doc.Verify().TrustSelfSigned(true).SkipRevocationCheck(true).Signatures()
	if len(verifyResults) == 0 {
		return nil, domain.ErrUnknownSignature
	}

	var foundSig *domain.PdfSignatureData
	for _, res := range verifyResults {
		sigData := &domain.PdfSignatureData{
			DocumentCode:     res.Contact, // Contact stores our unique document_code
			SignerSubject:    res.SignerName,
			SigningTime:      res.SigningTime,
			IsSignatureValid: res.Valid,
		}

		if res.Certificate != nil {
			sigData.CertificateDER = res.Certificate.Raw
			if sigData.SignerSubject == "" {
				sigData.SignerSubject = res.Certificate.Subject.CommonName
			}
		}

		foundSig = sigData
		break // Return primary signature
	}

	if foundSig == nil {
		return nil, domain.ErrUnknownSignature
	}

	hash := sha256.Sum256(pdfBytes)
	foundSig.ContentDigest = hash[:]

	return foundSig, nil
}

// extractSignerDisplayName returns a clean human-readable signer name from the X.509 certificate.
// Also gracefully strips legacy certs that stored raw DN strings like "CN=thuan, O=QuickSign" inside CommonName.
func extractSignerDisplayName(cert *x509.Certificate) string {
	if cert == nil {
		return "QuickSign Signer"
	}
	cn := strings.TrimSpace(cert.Subject.CommonName)
	if cn == "" && len(cert.Subject.Organization) > 0 {
		return strings.TrimSpace(cert.Subject.Organization[0])
	}
	if strings.Contains(cn, "=") {
		for _, part := range strings.Split(cn, ",") {
			seg := strings.TrimSpace(part)
			if eq := strings.Index(seg, "="); eq > 0 && strings.EqualFold(strings.TrimSpace(seg[:eq]), "CN") {
				if val := strings.TrimSpace(seg[eq+1:]); val != "" {
					return val
				}
			}
		}
	}
	return cn
}

// openPdfWithHeaderOffsetFallback opens a PDF byte slice and falls back to trimming leading
// bytes (such as UTF-8 BOM or accidental leading newlines) before '%PDF-' within the first 1024 bytes.
func openPdfWithHeaderOffsetFallback(pdfBytes []byte) (*pdfsign.Document, error) {
	doc, err := pdfsign.Open(bytes.NewReader(pdfBytes), int64(len(pdfBytes)))
	if err == nil {
		return doc, nil
	}

	trimmed := trimLeadingBytesBeforePdfHeader(pdfBytes)
	if len(trimmed) < len(pdfBytes) {
		if retryDoc, retryErr := pdfsign.Open(bytes.NewReader(trimmed), int64(len(trimmed))); retryErr == nil {
			return retryDoc, nil
		}
	}

	return nil, err
}
