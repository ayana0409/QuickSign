package domain

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"time"
)

var (
	ErrEmptyFileContent         = errors.New("file content cannot be empty")
	ErrInvalidPdfFormat         = errors.New("invalid PDF format: missing PDF magic header")
	ErrEmptyJsonPayload         = errors.New("JSON payload cannot be empty")
	ErrCertNotFound             = errors.New("active certificate not found for user")
	ErrCertRevoked              = errors.New("certificate was revoked before or at the time of signing")
	ErrCertExpired              = errors.New("certificate was expired at the time of signing")
	ErrSigningFailed            = errors.New("cryptographic signing operation failed")
	ErrInvalidSigningAppearance = errors.New("invalid signing appearance configuration")
)

type PaperSizeType string

const (
	PaperSizeAuto        PaperSizeType = "AUTO"
	PaperSizeA4Portrait  PaperSizeType = "A4_PORTRAIT"
	PaperSizeA4Landscape PaperSizeType = "A4_LANDSCAPE"
	PaperSizeLetter      PaperSizeType = "LETTER"
	PaperSizeCustom      PaperSizeType = "CUSTOM"
)

type SigningAppearanceMode string

const (
	AppearanceModeCoordinate SigningAppearanceMode = "COORDINATE"
	AppearanceModeMargin     SigningAppearanceMode = "MARGIN"
)

type MarginEdgeType string

const (
	MarginEdgeBottom MarginEdgeType = "BOTTOM"
	MarginEdgeTop    MarginEdgeType = "TOP"
	MarginEdgeLeft   MarginEdgeType = "LEFT"
	MarginEdgeRight  MarginEdgeType = "RIGHT"
)

type SigningPageScopeType string

const (
	PageScopeAllPages SigningPageScopeType = "ALL_PAGES"
	PageScopeLastPage SigningPageScopeType = "LAST_PAGE"
)

type CustomPaperDimensions struct {
	WidthPt  float64 `json:"widthPt"`
	HeightPt float64 `json:"heightPt"`
}

type CoordinatePlacement struct {
	PageTarget string  `json:"pageTarget"`
	XRatio     float64 `json:"xRatio"`
	YRatio     float64 `json:"yRatio"`
	WidthPt    float64 `json:"widthPt"`
	HeightPt   float64 `json:"heightPt"`
}

type MarginPlacement struct {
	Edge      MarginEdgeType       `json:"edge"`
	OffsetPt  float64              `json:"offsetPt"`
	PageScope SigningPageScopeType `json:"pageScope"`
	ShowQr    bool                 `json:"showQr"`
}

// SigningAppearanceConfig controls visual placement, paper reference, and verify link embedding for PDF signatures.
type SigningAppearanceConfig struct {
	PaperSize         PaperSizeType          `json:"paperSize"`
	CustomPaper       *CustomPaperDimensions `json:"customPaper,omitempty"`
	Mode              SigningAppearanceMode  `json:"mode"`
	Coordinate        *CoordinatePlacement   `json:"coordinate,omitempty"`
	Margin            *MarginPlacement       `json:"margin,omitempty"`
	IncludeVerifyLink bool                   `json:"includeVerifyLink"`
}

// DefaultSigningAppearance returns the platform default configuration (A4 portrait, bottom-right coordinate box on last page).
func DefaultSigningAppearance() SigningAppearanceConfig {
	return SigningAppearanceConfig{
		PaperSize: PaperSizeA4Portrait,
		Mode:      AppearanceModeCoordinate,
		Coordinate: &CoordinatePlacement{
			PageTarget: "LAST",
			XRatio:     0.60,
			YRatio:     0.05,
			WidthPt:    200,
			HeightPt:   60,
		},
		Margin: &MarginPlacement{
			Edge:      MarginEdgeBottom,
			OffsetPt:  14,
			PageScope: PageScopeAllPages,
			ShowQr:    false,
		},
		IncludeVerifyLink: true,
	}
}

// FallbackPageDimensions returns width/height in PDF points based on PaperSize for pages missing box metadata.
func (c SigningAppearanceConfig) FallbackPageDimensions() (float64, float64) {
	switch c.PaperSize {
	case PaperSizeA4Landscape:
		return 842, 595
	case PaperSizeLetter:
		return 612, 792
	case PaperSizeCustom:
		if c.CustomPaper != nil && c.CustomPaper.WidthPt >= 100 && c.CustomPaper.HeightPt >= 100 {
			return c.CustomPaper.WidthPt, c.CustomPaper.HeightPt
		}
		return 595, 842
	default:
		return 595, 842
	}
}

// Validate normalizes optional sub-configs and enforces all numeric and enum invariants.
func (c *SigningAppearanceConfig) Validate() error {
	if c == nil {
		return ErrInvalidSigningAppearance
	}

	if c.PaperSize == "" {
		c.PaperSize = PaperSizeA4Portrait
	}
	switch c.PaperSize {
	case PaperSizeAuto, PaperSizeA4Portrait, PaperSizeA4Landscape, PaperSizeLetter, PaperSizeCustom:
	default:
		return ErrInvalidSigningAppearance
	}

	if c.PaperSize == PaperSizeCustom {
		if c.CustomPaper == nil ||
			!isFiniteInRange(c.CustomPaper.WidthPt, 100, 3000) ||
			!isFiniteInRange(c.CustomPaper.HeightPt, 100, 3000) {
			return ErrInvalidSigningAppearance
		}
	}

	if c.Mode == "" {
		c.Mode = AppearanceModeCoordinate
	}
	switch c.Mode {
	case AppearanceModeCoordinate, AppearanceModeMargin:
	default:
		return ErrInvalidSigningAppearance
	}

	if c.Coordinate == nil {
		def := DefaultSigningAppearance().Coordinate
		c.Coordinate = def
	}
	if strings.TrimSpace(c.Coordinate.PageTarget) == "" {
		c.Coordinate.PageTarget = "LAST"
	}
	if !strings.EqualFold(strings.TrimSpace(c.Coordinate.PageTarget), "LAST") {
		return ErrInvalidSigningAppearance
	}
	if !isFiniteInRange(c.Coordinate.XRatio, 0, 1) ||
		!isFiniteInRange(c.Coordinate.YRatio, 0, 1) ||
		!isFiniteInRange(c.Coordinate.WidthPt, 80, 500) ||
		!isFiniteInRange(c.Coordinate.HeightPt, 24, 300) {
		return ErrInvalidSigningAppearance
	}

	if c.Margin == nil {
		def := DefaultSigningAppearance().Margin
		c.Margin = def
	}
	switch c.Margin.Edge {
	case MarginEdgeBottom, MarginEdgeTop, MarginEdgeLeft, MarginEdgeRight:
	default:
		return ErrInvalidSigningAppearance
	}
	switch c.Margin.PageScope {
	case PageScopeAllPages, PageScopeLastPage:
	default:
		return ErrInvalidSigningAppearance
	}
	if !isFiniteInRange(c.Margin.OffsetPt, 8, 120) {
		return ErrInvalidSigningAppearance
	}

	return nil
}

func isFiniteInRange(v, minVal, maxVal float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= minVal && v <= maxVal
}

// DocumentType represents the format of signed documents.
type DocumentType string

const (
	DocumentTypePdf  DocumentType = "PDF"
	DocumentTypeJson DocumentType = "JSON"
)

// SignPdfInput holds all input parameters required to digitally sign a PDF document.
type SignPdfInput struct {
	FileContent   []byte
	FileName      string
	UserID        string
	CertificateID string
	ApiKeyID      *string
	Reason        string
	Location      string
	Appearance    *SigningAppearanceConfig
}

// HasPdfMagicHeader checks whether the '%PDF-' header appears within the first 1024 bytes
// per ISO 32000-1, accommodating files with leading UTF-8 BOM or whitespace.
func HasPdfMagicHeader(data []byte) bool {
	if len(data) < 5 {
		return false
	}
	limit := len(data)
	if limit > 1024 {
		limit = 1024
	}
	return bytes.Contains(data[:limit], []byte("%PDF-"))
}

// Validate checks that the PDF signing input satisfies invariants.
func (i *SignPdfInput) Validate() error {
	if len(i.FileContent) == 0 {
		return ErrEmptyFileContent
	}
	if !HasPdfMagicHeader(i.FileContent) {
		return ErrInvalidPdfFormat
	}
	if strings.TrimSpace(i.UserID) == "" {
		return ErrEmptyUserID
	}
	if strings.TrimSpace(i.Reason) == "" {
		i.Reason = "Digital Signature"
	}
	if strings.TrimSpace(i.Location) == "" {
		i.Location = "Vietnam"
	}
	return nil
}

// SignPdfOutput represents the outcome of a PDF signing operation.
type SignPdfOutput struct {
	DocumentID     string
	SignedBytes    []byte
	DocumentCode   string
	DocumentName   string
	FileHash       string
	SignatureValue string
	CreatedAt      time.Time
}

// SignJsonInput holds parameters for creating a JSON Web Signature (JWS).
type SignJsonInput struct {
	Payload       []byte
	UserID        string
	CertificateID string
	ApiKeyID      *string
}

// Validate checks that the JSON signing input satisfies invariants.
func (i *SignJsonInput) Validate() error {
	if len(i.Payload) == 0 {
		return ErrEmptyJsonPayload
	}
	if strings.TrimSpace(i.UserID) == "" {
		return ErrEmptyUserID
	}
	return nil
}

// SignJsonOutput represents the result of signing structured JSON data into JWS.
type SignJsonOutput struct {
	DocumentID   string
	JwsToken     string
	DocumentCode string
	PayloadHash  string
	CreatedAt    time.Time
}
