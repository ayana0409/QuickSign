package http

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
)

const (
	// MaxPdfUploadBytes is the platform-wide 25 MB limit for uploaded PDF/verification payloads.
	MaxPdfUploadBytes int64 = 25 << 20
	// MaxUploadRequestBytes adds 1 MB for multipart/form-data boundaries and metadata fields.
	MaxUploadRequestBytes int64 = MaxPdfUploadBytes + (1 << 20)
	// MaxJsonSignRequestBytes caps JSON signing request bodies at 5 MB to prevent memory exhaustion.
	MaxJsonSignRequestBytes int64 = 5 << 20
)

func isRequestTooLargeError(err error) bool {
	var maxBytesErr *http.MaxBytesError
	return errors.As(err, &maxBytesErr)
}

// buildAttachmentContentDisposition constructs an RFC 6266 / RFC 8187 Content-Disposition header
// with both a sanitized ASCII fallback filename and a UTF-8 percent-encoded filename*.
func buildAttachmentContentDisposition(originalName, fallbackCode, suffix, ext string) string {
	normalizedExt := strings.TrimSpace(ext)
	if normalizedExt != "" && !strings.HasPrefix(normalizedExt, ".") {
		normalizedExt = "." + normalizedExt
	}

	// Normalize Windows/Unix separators before taking base name so path traversal cannot survive.
	cleaned := strings.ReplaceAll(strings.TrimSpace(originalName), "\\", "/")
	base := filepath.Base(cleaned)
	if base == "." || base == "/" || base == "" {
		base = ""
	}

	if normalizedExt != "" && len(base) >= len(normalizedExt) && strings.EqualFold(base[len(base)-len(normalizedExt):], normalizedExt) {
		base = base[:len(base)-len(normalizedExt)]
	}

	base = sanitizeHeaderFilename(base)
	if base == "" {
		base = sanitizeHeaderFilename(fallbackCode)
	}
	if base == "" {
		base = "document"
	}

	utf8Name := base + suffix + normalizedExt
	asciiFallback := toASCIIFilenameFallback(base+suffix, fallbackCode+suffix) + normalizedExt

	return fmt.Sprintf("attachment; filename=\"%s\"; filename*=UTF-8''%s", asciiFallback, url.PathEscape(utf8Name))
}

func sanitizeHeaderFilename(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		// Strip ASCII control characters, DEL, quotes, backslashes, semicolons, and slashes.
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == ';' || r == '/' {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Trim(strings.TrimSpace(b.String()), ".")
}

func toASCIIFilenameFallback(name, fallback string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 0x20 && r <= 0x7e && r != '"' && r != '\\' && r != ';' && r != '/' {
			b.WriteRune(r)
		} else if r > 0x7e {
			b.WriteByte('_')
		}
	}
	res := strings.Trim(strings.TrimSpace(b.String()), "._")
	if res == "" {
		cleanFallback := sanitizeHeaderFilename(fallback)
		if cleanFallback != "" {
			return cleanFallback
		}
		return "document"
	}
	return res
}

// ClientIPExtractor resolves the caller IP while honoring X-Forwarded-For / X-Real-IP
// strictly when the direct TCP peer belongs to an explicitly configured trusted proxy CIDR.
// When trustedPrefixes is empty, forwarding headers are ignored (fail-closed).
type ClientIPExtractor struct {
	trustedPrefixes []netip.Prefix
}

// NewClientIPExtractor parses a list of trusted proxy CIDRs or single IP addresses.
func NewClientIPExtractor(cidrs []string) (*ClientIPExtractor, error) {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, raw := range cidrs {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "/") {
			p, err := netip.ParsePrefix(trimmed)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy CIDR '%s': %w", trimmed, err)
			}
			prefixes = append(prefixes, p)
			continue
		}
		addr, err := netip.ParseAddr(trimmed)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy IP '%s': %w", trimmed, err)
		}
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return &ClientIPExtractor{trustedPrefixes: prefixes}, nil
}

// Extract returns the verified client IP address for rate-limiting and audit logging.
func (e *ClientIPExtractor) Extract(r *http.Request) string {
	peerIPStr := parsePeerIP(r.RemoteAddr)
	peerAddr, err := netip.ParseAddr(peerIPStr)
	if err != nil {
		return peerIPStr
	}

	if e == nil || !e.isTrusted(peerAddr) {
		return peerAddr.String()
	}

	if cfIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
		if addr, parseErr := netip.ParseAddr(cfIP); parseErr == nil {
			return addr.String()
		}
	}

	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		// Walk right-to-left to find the first untrusted client IP appended by our proxy chain.
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := strings.TrimSpace(parts[i])
			if candidate == "" {
				continue
			}
			addr, parseErr := netip.ParseAddr(candidate)
			if parseErr != nil {
				continue
			}
			if !e.isTrusted(addr) {
				return addr.String()
			}
		}
	}

	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if addr, parseErr := netip.ParseAddr(xri); parseErr == nil {
			return addr.String()
		}
	}

	return peerAddr.String()
}

func (e *ClientIPExtractor) isTrusted(addr netip.Addr) bool {
	if e == nil || len(e.trustedPrefixes) == 0 {
		return false
	}
	unmapped := addr.Unmap()
	for _, p := range e.trustedPrefixes {
		if p.Contains(unmapped) || p.Contains(addr) {
			return true
		}
	}
	return false
}

func parsePeerIP(remoteAddr string) string {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(trimmed); err == nil {
		return host
	}
	return trimmed
}
