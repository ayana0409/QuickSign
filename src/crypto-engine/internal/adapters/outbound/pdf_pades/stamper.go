package pdf_pades

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/font"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"

	"quicksign/crypto-engine/internal/core/domain"
)

//go:embed assets/DejaVuSans.ttf
var dejavuSansTTF []byte

const embeddedFontName = "DejaVuSans"

var (
	pdfcpuInitOnce sync.Once
	pdfcpuInitErr  error
)

// ensurePdfCpuInitialized isolates pdfcpu's config and font directory inside os.TempDir()
// so it never fails in restricted containers, read-only $HOME environments, or sandboxes.
func ensurePdfCpuInitialized() error {
	pdfcpuInitOnce.Do(func() {
		baseDir, err := os.MkdirTemp("", "quicksign-pdfcpu-*")
		if err != nil {
			pdfcpuInitErr = fmt.Errorf("failed to create temp pdfcpu directory: %w", err)
			return
		}

		// Initialize pdfcpu's config and user font directory inside our process-local temp dir
		// so it never touches $HOME / AppData and supports embedded Unicode TTF fonts cleanly.
		if err := model.EnsureDefaultConfigAt(baseDir, true); err != nil {
			pdfcpuInitErr = fmt.Errorf("failed to initialize pdfcpu config in temp directory: %w", err)
			return
		}

		if err := font.InstallFontFromBytesQuiet(font.UserFontDir, embeddedFontName, dejavuSansTTF); err != nil {
			pdfcpuInitErr = fmt.Errorf("failed to install embedded TTF font for pdfcpu: %w", err)
			return
		}
		if err := font.ReloadUserFonts(context.Background()); err != nil {
			pdfcpuInitErr = fmt.Errorf("failed to reload embedded TTF font into pdfcpu: %w", err)
			return
		}
	})
	return pdfcpuInitErr
}

func newPdfCpuConfig() (*model.Configuration, error) {
	if err := ensurePdfCpuInitialized(); err != nil {
		return nil, err
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	// Keep classic xref tables for maximum compatibility with downstream PAdES signers and PDF readers.
	conf.WriteObjectStream = false
	conf.WriteXRefStream = false
	return conf, nil
}

func trimLeadingBytesBeforePdfHeader(pdfBytes []byte) []byte {
	limit := len(pdfBytes)
	if limit > 1024 {
		limit = 1024
	}
	if idx := bytes.Index(pdfBytes[:limit], []byte("%PDF-")); idx > 0 {
		return pdfBytes[idx:]
	}
	return pdfBytes
}

// inspectPageDimensions extracts page dimensions (respecting page orientation/boxes) via pdfcpu.
func inspectPageDimensions(pdfBytes []byte, fallback domain.SigningAppearanceConfig) ([]types.Dim, error) {
	conf, err := newPdfCpuConfig()
	if err == nil {
		dims, dimErr := api.PageDims(context.Background(), bytes.NewReader(pdfBytes), conf)
		if dimErr == nil && len(dims) > 0 {
			return dims, nil
		}
	}
	fbW, fbH := fallback.FallbackPageDimensions()
	return []types.Dim{{Width: fbW, Height: fbH}}, nil
}

// computeClampedCoordinateRect resolves normalized xRatio/yRatio and dimensions into safe PDF points within page bounds.
func computeClampedCoordinateRect(pageW, pageH float64, coord domain.CoordinatePlacement) (x, y, w, h float64) {
	const safeMargin = 8.0

	maxW := math.Max(domain.DefaultSigningAppearance().Coordinate.WidthPt/2, pageW-2*safeMargin)
	if maxW > 500 {
		maxW = 500
	}
	if pageW-2*safeMargin < maxW {
		maxW = math.Max(40, pageW-2*safeMargin)
	}

	maxH := math.Max(24, pageH-2*safeMargin)
	if maxH > 300 {
		maxH = 300
	}

	w = clampFloat(coord.WidthPt, math.Min(80, maxW), maxW)
	h = clampFloat(coord.HeightPt, math.Min(24, maxH), maxH)

	maxX := math.Max(safeMargin, pageW-w-safeMargin)
	maxY := math.Max(safeMargin, pageH-h-safeMargin)

	x = clampFloat(coord.XRatio*pageW, safeMargin, maxX)
	y = clampFloat(coord.YRatio*pageH, safeMargin, maxY)
	return x, y, w, h
}

func clampFloat(v, minVal, maxVal float64) float64 {
	if maxVal < minVal {
		return minVal
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

// addCoordinateVerifyLinkAnnotation attaches a clickable URI Link Annotation with a unique per-document ID
// on the target page prior to PAdES signing so it never collides with existing annotations (e.g. "pdfcpu")
// and its URI string is cryptographically protected inside /ByteRange.
func addCoordinateVerifyLinkAnnotation(pdfBytes []byte, pageNum int, x, y, w, h float64, verifyURL, docCode string) ([]byte, error) {
	if strings.TrimSpace(verifyURL) == "" {
		return pdfBytes, nil
	}

	conf, err := newPdfCpuConfig()
	if err != nil {
		return nil, err
	}
	rect := types.NewRectangle(x, y, x+w, y+h)
	annotID := fmt.Sprintf("quicksign-verify-%s-p%d", strings.TrimSpace(docCode), pageNum)
	link := model.NewLinkAnnotation(
		*rect,
		0,
		"Verify QuickSign Digital Signature",
		annotID,
		"",
		model.AnnPrint,
		nil,
		nil,
		verifyURL,
		nil,
		false,
		0,
		model.BSSolid,
	)

	var out bytes.Buffer
	err = api.AddAnnotations(
		context.Background(),
		bytes.NewReader(pdfBytes),
		&out,
		[]string{strconv.Itoa(pageNum)},
		link,
		conf,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to add verify URI link annotation: %w", err)
	}
	return out.Bytes(), nil
}

// applyCoordinateStamping renders a clean bordered signature card (QR code on the left + multi-line
// Unicode Vietnamese text on the right) at the clamped (x, y) position on the last page, plus a full-area
// clickable URI link annotation prior to invisible PAdES signing so nothing blocks link clicks.
func applyCoordinateStamping(
	pdfBytes []byte,
	pageNum int,
	x, y, w, h float64,
	signerDisplayName, timestampUTC, docCode string,
	qrPNG []byte,
	verifyURL string,
	includeVerifyLink bool,
) ([]byte, error) {
	conf, err := newPdfCpuConfig()
	if err != nil {
		return nil, err
	}

	qrSize := math.Min(h-10, w*0.30)
	if qrSize < 20 {
		qrSize = math.Max(14, h-8)
	}
	if qrSize > 52 {
		qrSize = 52
	}

	// Calculate font size so 4 lines fit comfortably inside the requested card width and height.
	availTextW := math.Max(60, w-qrSize-18)
	lines := []string{
		"Digitally signed by:",
		signerDisplayName,
		timestampUTC,
		docCode,
	}
	maxChars := 1
	for _, line := range lines {
		if n := len([]rune(line)); n > maxChars {
			maxChars = n
		}
	}
	sizeByWidth := int(math.Floor(availTextW / (float64(maxChars) * 0.58)))
	sizeByHeight := int(math.Floor((h - 12) / (float64(len(lines)) * 1.35)))
	fontSize := sizeByWidth
	if sizeByHeight < fontSize {
		fontSize = sizeByHeight
	}
	if fontSize > 8 {
		fontSize = 8
	}
	if fontSize < 5 {
		fontSize = 5
	}

	textContent := strings.Join(lines, "\n")
	leftPadding := qrSize + 12
	vPad := math.Max(5, (h-float64(len(lines)*fontSize)*1.3)/2)

	// 1. Stamp bordered signature card with multi-line Unicode text (reserving left padding for QR).
	textDesc := fmt.Sprintf(
		"fontname:%s, points:%d, pos:bl, off:%.2f %.2f, rot:0, scale:1 abs, align:l, color:0.1 0.12 0.15, opacity:1.0",
		embeddedFontName,
		fontSize,
		x,
		y,
	)
	textWm, err := api.TextWatermark(context.Background(), textContent, textDesc, true, false, types.POINTS, conf)
	if err != nil {
		return nil, fmt.Errorf("failed to build coordinate text stamp: %w", err)
	}
	bgColor := model.DefaultWatermarkConfig().Color
	bgColor.R, bgColor.G, bgColor.B = 0.97, 0.98, 0.99
	borderColor := model.DefaultWatermarkConfig().Color
	borderColor.R, borderColor.G, borderColor.B = 0.78, 0.83, 0.88
	textWm.BgColor = &bgColor
	textWm.BorderColor = &borderColor
	textWm.BorderWidth = 0.8
	textWm.MLeft = leftPadding
	textWm.MRight = 8
	textWm.MTop = vPad
	textWm.MBot = vPad

	// Do NOT set textWm.URL here because pdfcpu hardcodes the link annotation ID to "pdfcpu",
	// which fails with "duplicate annotation with id:pdfcpu" on PDFs that already contain one.
	// Instead, we attach a uniquely-identified Link Annotation right after stamping.
	selectedPages := []string{strconv.Itoa(pageNum)}
	var textBuf bytes.Buffer
	if err := api.AddWatermarks(
		context.Background(),
		bytes.NewReader(pdfBytes),
		&textBuf,
		selectedPages,
		textWm,
		conf,
	); err != nil {
		return nil, fmt.Errorf("failed to stamp coordinate signature card: %w", err)
	}
	resultBytes := textBuf.Bytes()

	// 2. Stamp the QR code PNG neatly inside the reserved left slot of the signature card.
	if len(qrPNG) > 0 {
		// qrPNG is encoded at 128x128px; scale abs converts pixel size into exact PDF points.
		qrScale := qrSize / 128.0
		qrX := x + 6
		qrY := y + math.Max(4, (h-qrSize)/2)
		qrDesc := fmt.Sprintf("pos:bl, off:%.2f %.2f, rot:0, scale:%.4f abs", qrX, qrY, qrScale)
		qrWm, err := api.ImageWatermarkForReader(
			context.Background(),
			bytes.NewReader(qrPNG),
			qrDesc,
			true,
			false,
			types.POINTS,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to build coordinate QR stamp: %w", err)
		}

		var qrBuf bytes.Buffer
		if err := api.AddWatermarks(
			context.Background(),
			bytes.NewReader(resultBytes),
			&qrBuf,
			selectedPages,
			qrWm,
			conf,
		); err != nil {
			return nil, fmt.Errorf("failed to stamp coordinate QR code: %w", err)
		}
		resultBytes = qrBuf.Bytes()
	}

	// 3. Attach full-card clickable URI Link Annotation with a unique per-document ID.
	if includeVerifyLink && strings.TrimSpace(verifyURL) != "" {
		resultBytes, err = addCoordinateVerifyLinkAnnotation(resultBytes, pageNum, x, y, w, h, verifyURL, docCode)
		if err != nil {
			return nil, err
		}
	}

	return resultBytes, nil
}

// applyMarginStamping stamps a single-line signature banner along one of the 4 page edges
// (with optional clickable URI link annotation and optional QR code) prior to PAdES signing.
func applyMarginStamping(
	pdfBytes []byte,
	dims []types.Dim,
	bannerText string,
	qrPNG []byte,
	verifyURL string,
	appearance domain.SigningAppearanceConfig,
) ([]byte, error) {
	conf, err := newPdfCpuConfig()
	if err != nil {
		return nil, err
	}

	margin := appearance.Margin
	if margin == nil {
		margin = domain.DefaultSigningAppearance().Margin
	}

	lastPage := len(dims)
	if lastPage < 1 {
		lastPage = 1
	}

	selectedPages := []string{fmt.Sprintf("1-%d", lastPage)}
	if margin.PageScope == domain.PageScopeLastPage {
		selectedPages = []string{strconv.Itoa(lastPage)}
	}

	// Choose font size so the single-line banner fits comfortably along the shortest targeted edge.
	minSpan := math.MaxFloat64
	startIdx := 0
	if margin.PageScope == domain.PageScopeLastPage {
		startIdx = lastPage - 1
	}
	for i := startIdx; i < len(dims); i++ {
		span := dims[i].Width
		if margin.Edge == domain.MarginEdgeLeft || margin.Edge == domain.MarginEdgeRight {
			span = dims[i].Height
		}
		if span > 0 && span < minSpan {
			minSpan = span
		}
	}
	if minSpan == math.MaxFloat64 || minSpan <= 0 {
		minSpan = 595
	}

	availableSpan := math.Max(120, minSpan-32)
	if margin.ShowQr {
		availableSpan = math.Max(100, availableSpan-36)
	}
	charCount := float64(len([]rune(bannerText)))
	if charCount < 1 {
		charCount = 1
	}
	// Average glyph width for DejaVuSans is ~0.56 * fontSize.
	estimatedSize := int(math.Floor(availableSpan / (charCount * 0.56)))
	fontSize := estimatedSize
	if fontSize > 8 {
		fontSize = 8
	}
	if fontSize < 5 {
		fontSize = 5
	}

	offset := margin.OffsetPt
	var pos string
	var dx, dy, rot float64
	var qrPos string
	var qrDx, qrDy float64

	switch margin.Edge {
	case domain.MarginEdgeTop:
		pos = "tc"
		dx, dy, rot = 0, -offset, 0
		qrPos, qrDx, qrDy = "tr", -offset, -offset
	case domain.MarginEdgeLeft:
		pos = "l"
		dx, dy, rot = offset, 0, 90
		qrPos, qrDx, qrDy = "bl", offset, offset
	case domain.MarginEdgeRight:
		pos = "r"
		dx, dy, rot = -offset, 0, -90
		qrPos, qrDx, qrDy = "br", -offset, offset
	default: // BOTTOM
		pos = "bc"
		dx, dy, rot = 0, offset, 0
		qrPos, qrDx, qrDy = "br", -offset, offset
	}

	desc := fmt.Sprintf(
		"fontname:%s, points:%d, pos:%s, off:%.2f %.2f, rot:%.0f, scale:1 abs, color:0.15 0.15 0.15, opacity:0.95",
		embeddedFontName,
		fontSize,
		pos,
		dx,
		dy,
		rot,
	)

	wm, err := api.TextWatermark(context.Background(), bannerText, desc, true, false, types.POINTS, conf)
	if err != nil {
		return nil, fmt.Errorf("failed to build margin text stamp: %w", err)
	}
	// Assign URL directly on struct to avoid delimiter conflicts with colons in http:// URLs.
	if appearance.IncludeVerifyLink && strings.TrimSpace(verifyURL) != "" {
		wm.URL = verifyURL
	}

	var stampedBuf bytes.Buffer
	if err := api.AddWatermarks(
		context.Background(),
		bytes.NewReader(pdfBytes),
		&stampedBuf,
		selectedPages,
		wm,
		conf,
	); err != nil {
		// Fallback when input PDF already contains a "pdfcpu" link annotation on the same page:
		// stamp the visible margin text without wm.URL so signing succeeds cleanly.
		if wm.URL != "" && strings.Contains(err.Error(), "duplicate annotation") {
			wm.URL = ""
			stampedBuf.Reset()
			if retryErr := api.AddWatermarks(
				context.Background(),
				bytes.NewReader(pdfBytes),
				&stampedBuf,
				selectedPages,
				wm,
				conf,
			); retryErr != nil {
				return nil, fmt.Errorf("failed to stamp margin signature banner: %w", retryErr)
			}
		} else {
			return nil, fmt.Errorf("failed to stamp margin signature banner: %w", err)
		}
	}

	resultBytes := stampedBuf.Bytes()

	// Optionally stamp a compact QR code at the edge corner (using a single pre-encoded PNG stream).
	if margin.ShowQr && len(qrPNG) > 0 {
		qrDesc := fmt.Sprintf("pos:%s, off:%.2f %.2f, rot:0, scale:0.22 abs", qrPos, qrDx, qrDy)
		qrWm, err := api.ImageWatermarkForReader(
			context.Background(),
			bytes.NewReader(qrPNG),
			qrDesc,
			true,
			false,
			types.POINTS,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to build margin QR stamp: %w", err)
		}
		// Keep URI link annotation solely on the text banner to avoid duplicate pdfcpu link IDs on the same page.

		var qrBuf bytes.Buffer
		if err := api.AddWatermarks(
			context.Background(),
			bytes.NewReader(resultBytes),
			&qrBuf,
			selectedPages,
			qrWm,
			conf,
		); err != nil {
			return nil, fmt.Errorf("failed to stamp margin QR code: %w", err)
		}
		resultBytes = qrBuf.Bytes()
	}

	return resultBytes, nil
}
