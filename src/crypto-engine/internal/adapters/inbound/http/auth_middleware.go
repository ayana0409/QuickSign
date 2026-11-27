package http

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
)

type contextKey string

const (
	UserIDContextKey   contextKey = "userId"
	ApiKeyIDContextKey contextKey = "apiKeyId"
	ScopesContextKey   contextKey = "scopes"
)

// AuthMiddleware provides cryptographically verified JWT Bearer (JWKS) and X-API-Key authentication.
type AuthMiddleware struct {
	repoPort      ports.DocumentRepositoryPort
	authCachePort ports.AuthCachePort
	jwtVerifier   ports.JwtVerifierPort
}

// NewAuthMiddleware constructs a new AuthMiddleware.
// If jwtVerifier is nil, Bearer JWT requests fail closed with 401 UNAUTHORIZED while X-API-Key remains active.
func NewAuthMiddleware(
	repoPort ports.DocumentRepositoryPort,
	authCachePort ports.AuthCachePort,
	jwtVerifier ports.JwtVerifierPort,
) *AuthMiddleware {
	return &AuthMiddleware{
		repoPort:      repoPort,
		authCachePort: authCachePort,
		jwtVerifier:   jwtVerifier,
	}
}

// RequireAuth validates either Authorization: Bearer <JWT> (verified via JWKS) or X-API-Key: <key>, checking for the given scope.
func (m *AuthMiddleware) RequireAuth(requiredScope string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apiKeyHeader := strings.TrimSpace(r.Header.Get("X-API-Key"))
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))

		// 1. Try API Key Authentication
		if apiKeyHeader != "" {
			hash := sha256.Sum256([]byte(apiKeyHeader))
			hashHex := hex.EncodeToString(hash[:])

			var cachedItem = false
			item, err := m.authCachePort.GetApiKey(r.Context(), hashHex)
			if err == nil && item != nil {
				cachedItem = true
			}

			if !cachedItem {
				dbItem, dbErr := m.repoPort.GetApiKeyBySecretHash(r.Context(), hashHex)
				if dbErr != nil || dbItem == nil {
					WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid API Key supplied.", nil)
					return
				}
				item = dbItem
				_ = m.authCachePort.SetApiKey(r.Context(), hashHex, item, 15*time.Minute)
			}

			if !item.IsActive {
				WriteError(w, http.StatusUnauthorized, "API_KEY_REVOKED", "The supplied API Key has been revoked or deactivated.", nil)
				return
			}

			if requiredScope != "" && !item.HasScope(requiredScope) {
				WriteError(w, http.StatusForbidden, "API_KEY_SCOPE_INSUFFICIENT", fmt.Sprintf("API Key lacks required scope '%s'.", requiredScope), nil)
				return
			}

			ctx := context.WithValue(r.Context(), UserIDContextKey, item.UserID)
			ctx = context.WithValue(ctx, ApiKeyIDContextKey, item.ID)
			ctx = context.WithValue(ctx, ScopesContextKey, item.Scopes)
			next(w, r.WithContext(ctx))
			return
		}

		// 2. Try Bearer JWT Authentication (strict cryptographic verification via JWKS — fail-closed)
		if authHeader != "" && strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			tokenStr := strings.TrimSpace(authHeader[7:])
			if tokenStr == "" || m.jwtVerifier == nil {
				WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "JWT verification is not available or token is empty.", nil)
				return
			}

			claims, err := m.jwtVerifier.VerifyAccessToken(r.Context(), tokenStr)
			if err != nil {
				switch {
				case errors.Is(err, domain.ErrTokenExpired):
					WriteError(w, http.StatusUnauthorized, "SESSION_EXPIRED", "JWT token has expired.", nil)
				case errors.Is(err, domain.ErrJwksUnavailable):
					WriteError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "Identity verification service is temporarily unavailable.", nil)
				default:
					WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid or unverified Bearer JWT token.", nil)
				}
				return
			}

			if strings.TrimSpace(claims.Subject) == "" {
				WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "User identity claim ('sub') not found in token.", nil)
				return
			}

			ctx := context.WithValue(r.Context(), UserIDContextKey, claims.Subject)
			next(w, r.WithContext(ctx))
			return
		}

		// 3. Neither header provided
		WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required. Provide 'Authorization: Bearer <token>' or 'X-API-Key'.", nil)
	}
}

// OptionalAuth validates authentication headers if present, allowing the request to proceed anonymously if absent or invalid.
func (m *AuthMiddleware) OptionalAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apiKeyHeader := strings.TrimSpace(r.Header.Get("X-API-Key"))
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))

		if apiKeyHeader != "" {
			hash := sha256.Sum256([]byte(apiKeyHeader))
			hashHex := hex.EncodeToString(hash[:])
			item, _ := m.authCachePort.GetApiKey(r.Context(), hashHex)
			if item == nil {
				item, _ = m.repoPort.GetApiKeyBySecretHash(r.Context(), hashHex)
			}
			if item != nil && item.IsActive {
				ctx := context.WithValue(r.Context(), UserIDContextKey, item.UserID)
				ctx = context.WithValue(ctx, ApiKeyIDContextKey, item.ID)
				next(w, r.WithContext(ctx))
				return
			}
		}

		if authHeader != "" && strings.HasPrefix(strings.ToLower(authHeader), "bearer ") && m.jwtVerifier != nil {
			tokenStr := strings.TrimSpace(authHeader[7:])
			if tokenStr != "" {
				if claims, err := m.jwtVerifier.VerifyAccessToken(r.Context(), tokenStr); err == nil && strings.TrimSpace(claims.Subject) != "" {
					ctx := context.WithValue(r.Context(), UserIDContextKey, claims.Subject)
					next(w, r.WithContext(ctx))
					return
				}
			}
		}

		next(w, r)
	}
}

// ErrorResponse represents standardized backend error payloads (ADR 0001 §1).
type ErrorResponse struct {
	ErrorCode  string         `json:"errorCode"`
	HttpStatus int            `json:"httpStatus"`
	Timestamp  string         `json:"timestamp"`
	TraceID    string         `json:"traceId"`
	Details    map[string]any `json:"details,omitempty"`
	Message    string         `json:"message,omitempty"`
}

// WriteError writes a standardized JSON error response and logs server/client error details for observability.
func WriteError(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	traceID := uuid.New().String()
	if status >= http.StatusInternalServerError {
		log.Printf("[ERROR] HTTP %d %s (traceId=%s): %s", status, code, traceID, message)
	} else if status >= http.StatusBadRequest {
		log.Printf("[WARN] HTTP %d %s (traceId=%s): %s", status, code, traceID, message)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	resp := ErrorResponse{
		ErrorCode:  code,
		HttpStatus: status,
		Timestamp:  time.Now().UTC().Format(time.RFC3339),
		TraceID:    traceID,
		Message:    message,
		Details:    details,
	}

	_ = json.NewEncoder(w).Encode(resp)
}
