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
	"sync"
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

	apiKeyCacheTTL            = 15 * time.Minute
	apiKeyUsageQueueSize      = 256
	apiKeyUsageWorkerCount    = 2
	apiKeyUsageThrottleWindow = 60 * time.Second
	apiKeyThrottleMapMaxCap   = 2048
)

type apiKeyUsageTask struct {
	apiKeyID string
	usedAt   time.Time
}

// AuthMiddleware provides cryptographically verified JWT Bearer (JWKS) and X-API-Key authentication,
// plus non-blocking background persistence of API Key last_used_at timestamps.
type AuthMiddleware struct {
	repoPort      ports.DocumentRepositoryPort
	authCachePort ports.AuthCachePort
	jwtVerifier   ports.JwtVerifierPort

	usageMu       sync.Mutex
	closed        bool
	lastQueued    map[string]time.Time
	usageQueue    chan apiKeyUsageTask
	usageWg       sync.WaitGroup
	closeOnce     sync.Once
}

// NewAuthMiddleware constructs a new AuthMiddleware and starts its bounded background usage workers.
// If jwtVerifier is nil, Bearer JWT requests fail closed with 401 UNAUTHORIZED while X-API-Key remains active.
func NewAuthMiddleware(
	repoPort ports.DocumentRepositoryPort,
	authCachePort ports.AuthCachePort,
	jwtVerifier ports.JwtVerifierPort,
) *AuthMiddleware {
	mw := &AuthMiddleware{
		repoPort:      repoPort,
		authCachePort: authCachePort,
		jwtVerifier:   jwtVerifier,
		lastQueued:    make(map[string]time.Time),
		usageQueue:    make(chan apiKeyUsageTask, apiKeyUsageQueueSize),
	}

	if repoPort != nil {
		for range apiKeyUsageWorkerCount {
			mw.usageWg.Add(1)
			go mw.runUsageWorker()
		}
	}

	return mw
}

// Close flushes pending API Key usage updates and terminates background workers cleanly.
func (m *AuthMiddleware) Close() {
	if m == nil {
		return
	}
	m.closeOnce.Do(func() {
		m.usageMu.Lock()
		m.closed = true
		close(m.usageQueue)
		m.usageMu.Unlock()

		m.usageWg.Wait()
	})
}

func (m *AuthMiddleware) runUsageWorker() {
	defer m.usageWg.Done()
	for task := range m.usageQueue {
		if m.repoPort == nil || strings.TrimSpace(task.apiKeyID) == "" {
			continue
		}
		updateCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := m.repoPort.UpdateApiKeyLastUsedAt(updateCtx, task.apiKeyID, task.usedAt); err != nil {
			log.Printf("[WARN] Background update of api_keys.last_used_at failed for key '%s': %v", task.apiKeyID, err)
		}
		cancel()
	}
}

// recordApiKeyUsageAsync enqueues a throttled (max once per 60s per key) non-blocking update of last_used_at.
func (m *AuthMiddleware) recordApiKeyUsageAsync(apiKeyID string, now time.Time) {
	if m == nil || m.repoPort == nil || strings.TrimSpace(apiKeyID) == "" {
		return
	}

	m.usageMu.Lock()
	defer m.usageMu.Unlock()

	if m.closed {
		return
	}

	if last, ok := m.lastQueued[apiKeyID]; ok && now.Sub(last) < apiKeyUsageThrottleWindow {
		return
	}

	// Prevent unbounded map growth when many distinct API keys are used over a long uptime.
	if len(m.lastQueued) >= apiKeyThrottleMapMaxCap {
		cutoff := now.Add(-apiKeyUsageThrottleWindow)
		for k, ts := range m.lastQueued {
			if ts.Before(cutoff) {
				delete(m.lastQueued, k)
			}
		}
		if len(m.lastQueued) >= apiKeyThrottleMapMaxCap {
			clear(m.lastQueued)
		}
	}

	select {
	case m.usageQueue <- apiKeyUsageTask{apiKeyID: apiKeyID, usedAt: now}:
		m.lastQueued[apiKeyID] = now
	default:
		// Drop non-blockingly when the queue is saturated so cryptographic endpoints never stall.
	}
}

func (m *AuthMiddleware) resolveApiKey(ctx context.Context, rawApiKey string) (*domain.ApiKeyCacheItem, error) {
	hash := sha256.Sum256([]byte(rawApiKey))
	hashHex := hex.EncodeToString(hash[:])

	if m.authCachePort != nil {
		if cached, err := m.authCachePort.GetApiKey(ctx, hashHex); err == nil && cached != nil {
			return cached, nil
		}
	}

	if m.repoPort == nil {
		return nil, nil
	}

	dbItem, dbErr := m.repoPort.GetApiKeyBySecretHash(ctx, hashHex)
	if dbErr != nil || dbItem == nil {
		return nil, dbErr
	}

	if m.authCachePort != nil {
		_ = m.authCachePort.SetApiKey(ctx, hashHex, dbItem, apiKeyCacheTTL)
	}

	return dbItem, nil
}

// RequireAuth validates either Authorization: Bearer <JWT> (verified via JWKS) or X-API-Key: <key>, checking for the given scope.
func (m *AuthMiddleware) RequireAuth(requiredScope string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apiKeyHeader := strings.TrimSpace(r.Header.Get("X-API-Key"))
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))

		// 1. Try API Key Authentication
		if apiKeyHeader != "" {
			item, err := m.resolveApiKey(r.Context(), apiKeyHeader)
			if err != nil || item == nil {
				WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "Invalid API Key supplied.", nil)
				return
			}

			if !item.IsActive {
				WriteError(w, http.StatusUnauthorized, "API_KEY_REVOKED", "The supplied API Key has been revoked or deactivated.", nil)
				return
			}

			now := time.Now().UTC()
			if item.IsExpired(now) {
				WriteError(w, http.StatusUnauthorized, "API_KEY_EXPIRED", "The supplied API Key has expired.", nil)
				return
			}

			if requiredScope != "" && !item.HasScope(requiredScope) {
				WriteError(w, http.StatusForbidden, "API_KEY_SCOPE_INSUFFICIENT", fmt.Sprintf("API Key lacks required scope '%s'.", requiredScope), nil)
				return
			}

			m.recordApiKeyUsageAsync(item.ID, now)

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
			item, err := m.resolveApiKey(r.Context(), apiKeyHeader)
			now := time.Now().UTC()
			if err == nil && item != nil && item.IsActive && !item.IsExpired(now) && item.HasScope("verify") {
				m.recordApiKeyUsageAsync(item.ID, now)
				ctx := context.WithValue(r.Context(), UserIDContextKey, item.UserID)
				ctx = context.WithValue(ctx, ApiKeyIDContextKey, item.ID)
				ctx = context.WithValue(ctx, ScopesContextKey, item.Scopes)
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
