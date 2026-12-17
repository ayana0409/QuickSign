package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	httpSwagger "github.com/swaggo/http-swagger"

	// Register generated OpenAPI/Swagger specification for the HTTP router.
	_ "quicksign/crypto-engine/docs"
)

// RouterConfig contains dependencies for building the HTTP server router.
type RouterConfig struct {
	AuthMiddleware    *AuthMiddleware
	SignHandler       *SignHandler
	VerifyHandler     *VerifyHandler
	DocumentHandler   *DocumentHandler
	IPExtractor       *ClientIPExtractor
	VerifyFileLimiter *ShardedRateLimiter
	VerifyCodeLimiter *ShardedRateLimiter
	SignLimiter       *ShardedRateLimiter
	// AllowedOrigins restricts CORS Access-Control-Allow-Origin to explicit origins in production.
	AllowedOrigins []string
	// DevMode enables the Swagger UI at /swagger/ when true (APP_ENV=development).
	DevMode bool
}

// NewRouter sets up the HTTP mux with CORS, routes, and optional Swagger UI in dev mode.
func NewRouter(cfg RouterConfig) http.Handler {
	mux := http.NewServeMux()

	// Health check (exempt from rate limiting)
	mux.HandleFunc("GET /health", handleHealth)

	// Signing Endpoints (Require 'sign' scope / authentication, isolated from Verify rate limits)
	mux.HandleFunc("POST /api/v1/sign/pdf", RateLimitMiddleware("sign", cfg.SignLimiter, cfg.IPExtractor,
		cfg.AuthMiddleware.RequireAuth("sign", cfg.SignHandler.HandleSignPdf)))
	mux.HandleFunc("POST /api/v1/sign/json", RateLimitMiddleware("sign", cfg.SignLimiter, cfg.IPExtractor,
		cfg.AuthMiddleware.RequireAuth("sign", cfg.SignHandler.HandleSignJson)))

	// Verification Endpoints (Isolated per-IP buckets for file upload vs QR code lookup)
	mux.HandleFunc("POST /api/v1/verify/file", RateLimitMiddleware("verify-file", cfg.VerifyFileLimiter, cfg.IPExtractor,
		cfg.AuthMiddleware.OptionalAuth(cfg.VerifyHandler.HandleVerifyFile)))
	mux.HandleFunc("GET /api/v1/verify/code/{documentCode}", RateLimitMiddleware("verify-code", cfg.VerifyCodeLimiter, cfg.IPExtractor,
		cfg.VerifyHandler.HandleVerifyByCode))

	// Signed Document Download Endpoints (require 'sign' scope for API Keys; isolated from signing rate limits)
	if cfg.DocumentHandler != nil {
		mux.HandleFunc("GET /api/v1/documents/{id}/download", RateLimitMiddleware("download", cfg.SignLimiter, cfg.IPExtractor,
			cfg.AuthMiddleware.RequireAuth("sign", cfg.DocumentHandler.HandleDownloadDocument)))
		mux.HandleFunc("GET /api/v1/documents/code/{documentCode}/download", RateLimitMiddleware("download", cfg.SignLimiter, cfg.IPExtractor,
			cfg.AuthMiddleware.RequireAuth("sign", cfg.DocumentHandler.HandleDownloadDocumentByCode)))
	}

	// Swagger UI — only available in development mode
	if cfg.DevMode {
		// Redirect /swagger → /swagger/index.html for convenience
		mux.HandleFunc("GET /swagger", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/swagger/index.html", http.StatusMovedPermanently)
		})
		// Mount Swagger UI at /swagger/
		mux.Handle("/swagger/", httpSwagger.Handler(
			httpSwagger.URL("/swagger/doc.json"),
			httpSwagger.DeepLinking(true),
			httpSwagger.DocExpansion("list"),
			httpSwagger.DomID("swagger-ui"),
		))
	}

	return corsMiddleware(mux, cfg.AllowedOrigins, cfg.DevMode)
}

// handleHealth godoc
//
//	@Summary     Health check
//	@Description Returns service health status and timestamp
//	@Tags        Health
//	@Produce     json
//	@Success     200  {object}  map[string]any  "healthy"
//	@Router      /health [get]
func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"status":    "healthy",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"service":   "quicksign-crypto-engine",
	})
}

func corsMiddleware(next http.Handler, allowedOrigins []string, devMode bool) http.Handler {
	allowedSet := make(map[string]struct{}, len(allowedOrigins))
	for _, origin := range allowedOrigins {
		trimmed := strings.TrimRight(strings.TrimSpace(origin), "/")
		if trimmed != "" {
			allowedSet[strings.ToLower(trimmed)] = struct{}{}
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if devMode && len(allowedSet) == 0 {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		} else if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
			normalized := strings.ToLower(strings.TrimRight(origin, "/"))
			if _, ok := allowedSet[normalized]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
			}
		}

		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-API-Key, X-Document-Code")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Disposition, X-Document-Code, X-Document-Id")

		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}
