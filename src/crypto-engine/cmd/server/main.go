package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	vaultapi "github.com/hashicorp/vault/api"
	"google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	grpcAdapter "quicksign/crypto-engine/internal/adapters/inbound/grpc"
	httpAdapter "quicksign/crypto-engine/internal/adapters/inbound/http"
	"quicksign/crypto-engine/internal/adapters/outbound/jws_crypto"
	"quicksign/crypto-engine/internal/adapters/outbound/pdf_pades"
	"quicksign/crypto-engine/internal/adapters/outbound/postgres"
	"quicksign/crypto-engine/internal/adapters/outbound/redis"
	"quicksign/crypto-engine/internal/adapters/outbound/s3_storage"
	"quicksign/crypto-engine/internal/adapters/outbound/sso_jwks"
	vaultAdapter "quicksign/crypto-engine/internal/adapters/outbound/vault"
	"quicksign/crypto-engine/internal/config"
	"quicksign/crypto-engine/internal/core/ports"
	"quicksign/crypto-engine/internal/core/services"
	"quicksign/crypto-engine/pb"
)

// @title           QuickSign Crypto Engine API
// @version         1.0
// @description     Go Crypto Engine — HTTP REST API for PDF/JSON signing (PAdES & JWS) and document verification.
// @description     Supports dual authentication: JWT Bearer (Web Portal) and X-API-Key (third-party integrations).

// @contact.name    QuickSign Engineering
// @contact.url     https://github.com/quicksign

// @license.name    MIT
// @license.url     https://opensource.org/licenses/MIT

// @host     localhost:50052
// @BasePath /

// @securityDefinitions.apikey  BearerAuth
// @in                          header
// @name                        Authorization
// @description                 JWT Bearer token from QuickBite Identity — format: "Bearer {token}"

// @securityDefinitions.apikey  ApiKeyAuth
// @in                          header
// @name                        X-API-Key
// @description                 QuickSign API Key — format: "qs_live_{32-hex-bytes}"

// @tag.name         Signing
// @tag.description  Endpoints for signing PDF and JSON documents

// @tag.name         Verification
// @tag.description  Endpoints for verifying document integrity and QR code lookup

// @tag.name         Health
// @tag.description  Service health probe

func main() {
	log.Println("[INFO] Starting QuickSign Crypto Engine Services (gRPC & HTTP)...")

	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("[FATAL] Failed to load configuration: %v", err)
	}

	// 1. Initialize HashiCorp Vault Client & Adapter
	vaultConfig := vaultapi.DefaultConfig()
	vaultConfig.Address = cfg.VaultAddress
	vaultClient, err := vaultapi.NewClient(vaultConfig)
	if err != nil {
		log.Fatalf("[FATAL] Failed to initialize Vault client: %v", err)
	}

	if cfg.VaultToken != "" {
		vaultClient.SetToken(cfg.VaultToken)
	}

	vaultStore, err := vaultAdapter.NewHashiCorpVaultAdapter(vaultClient, cfg.VaultKVMount)
	if err != nil {
		log.Fatalf("[FATAL] Failed to initialize Vault adapter: %v", err)
	}

	// 2. Initialize PostgreSQL Repository
	ctx := context.Background()
	var pgRepo *postgres.PgxDocumentRepository
	if cfg.DatabaseURL != "" {
		repo, err := postgres.NewPgxDocumentRepository(ctx, cfg.DatabaseURL)
		if err != nil {
			log.Printf("[WARN] Failed to connect to PostgreSQL database: %v. Running in degraded mode.", err)
		} else {
			pgRepo = repo
			log.Println("[INFO] PostgreSQL connection pool initialized successfully.")
		}
	} else {
		log.Println("[WARN] DATABASE_URL not set in environment or .env. Running without database persistence.")
	}

	// 3. Initialize Redis Auth Cache Adapter (keep typed nil out of ports.AuthCachePort interface)
	var authCache ports.AuthCachePort
	if cfg.RedisAddr != "" {
		rCache, err := redis.NewRedisAuthCacheAdapter(cfg.RedisAddr, cfg.RedisPassword)
		if err != nil {
			log.Printf("[WARN] Redis ping failed: %v. Running with fallback in-memory/direct DB cache.", err)
		} else {
			authCache = rCache
			log.Println("[INFO] Redis auth cache connected successfully.")
		}
	}

	// 4. Initialize Cryptographic Adapters
	padesAdapter := pdf_pades.NewPadesPdfAdapter()
	jwsAdapter := jws_crypto.NewJwsAdapter()

	// 5. Initialize Core Application Services
	keyGenService, err := services.NewKeyGenService(vaultStore, cfg.VaultPathPrefix)
	if err != nil {
		log.Fatalf("[FATAL] Failed to initialize KeyGenService: %v", err)
	}

	// 5.5. Initialize S3 Document Storage Adapter (shared by gRPC cleanup and HTTP signing/download)
	var s3Adapter *s3_storage.S3StorageAdapter
	if cfg.S3Endpoint != "" && cfg.S3AccessKey != "" && cfg.S3SecretKey != "" {
		adapter, s3Err := s3_storage.NewS3StorageAdapter(s3_storage.S3Config{
			Endpoint:  cfg.S3Endpoint,
			Region:    cfg.S3Region,
			Bucket:    cfg.S3Bucket,
			KeyPrefix: cfg.S3KeyPrefix,
			AccessKey: cfg.S3AccessKey,
			SecretKey: cfg.S3SecretKey,
			UseSSL:    cfg.S3UseSSL,
			PathStyle: cfg.S3PathStyle,
		})
		if s3Err != nil {
			log.Printf("[WARN] Failed to initialize S3 storage adapter: %v. Signed PDFs will not be uploaded or deleted on S3.", s3Err)
		} else {
			s3Adapter = adapter
			log.Printf("[INFO] S3 storage adapter initialized (bucket='%s', prefix='%s', pathStyle=%v).", cfg.S3Bucket, cfg.S3KeyPrefix, cfg.S3PathStyle)
		}
	} else {
		log.Println("[WARN] S3_ENDPOINT / S3_ACCESS_KEY / S3_SECRET_KEY not configured. Running without S3 PDF storage.")
	}

	// 6. Setup gRPC Server (Port :50051)
	if strings.TrimSpace(cfg.GRPCSharedSecret) == "" {
		if !cfg.IsDevelopment() {
			log.Fatal("[FATAL] GRPC_SHARED_SECRET is required in non-development environments.")
		}
		log.Println("[WARN] GRPC_SHARED_SECRET is not set. Internal gRPC authentication is disabled in development mode.")
	}

	cryptoGrpcServer := grpcAdapter.NewCryptoGrpcServer(keyGenService, s3Adapter)
	grpcListenAddr := net.JoinHostPort(cfg.GRPCBindAddr, strconv.Itoa(cfg.GRPCPort))
	grpcListener, err := net.Listen("tcp", grpcListenAddr)
	if err != nil {
		log.Fatalf("[FATAL] Failed to listen on gRPC address %s: %v", grpcListenAddr, err)
	}

	grpcServer := grpc.NewServer(
		grpc.UnaryInterceptor(grpcAdapter.NewSharedSecretUnaryInterceptor(cfg.GRPCSharedSecret)),
	)
	pb.RegisterCryptoEngineServiceServer(grpcServer, cryptoGrpcServer)
	if cfg.IsDevelopment() {
		reflection.Register(grpcServer)
	}

	// 7. Setup HTTP REST Server (Port :50052)
	var httpServer *http.Server
	var signingService *services.SigningService
	var authMiddleware *httpAdapter.AuthMiddleware
	if pgRepo != nil {
		var err error
		signingService, err = services.NewSigningService(vaultStore, pgRepo, padesAdapter, jwsAdapter, cfg.WebPortalURL)
		if err != nil {
			log.Fatalf("[FATAL] Failed to initialize SigningService: %v", err)
		}
		if s3Adapter != nil {
			signingService.EnableStorage(s3Adapter, 4)
		}

		verifyService, err := services.NewVerificationService(pgRepo, authCache, padesAdapter, jwsAdapter)
		if err != nil {
			log.Fatalf("[FATAL] Failed to initialize VerificationService: %v", err)
		}

		var jwtVerifier ports.JwtVerifierPort
		if cfg.SSOAuthority != "" {
			verifier, jwksErr := sso_jwks.NewJwksJwtVerifier(sso_jwks.JwksVerifierConfig{
				Authority:          cfg.SSOAuthority,
				InsecureSkipVerify: cfg.SSOInsecureSkipVerify,
			})
			if jwksErr != nil {
				log.Printf("[WARN] Failed to initialize SSO JWKS JWT verifier: %v. Bearer JWT authentication will fail closed.", jwksErr)
			} else {
				jwtVerifier = verifier
				go func() {
					warmCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					if warmErr := verifier.WarmUp(warmCtx); warmErr != nil {
						log.Printf("[WARN] Initial JWKS warm-up from '%s' failed (will retry on first JWT request): %v", cfg.SSOAuthority, warmErr)
					} else {
						log.Printf("[INFO] SSO JWKS signing keys pre-loaded successfully from '%s'.", cfg.SSOAuthority)
					}
				}()
			}
		} else {
			log.Println("[WARN] SSO_AUTHORITY is not configured. Bearer JWT authentication will fail closed; only X-API-Key will be accepted.")
		}

		authMiddleware = httpAdapter.NewAuthMiddleware(pgRepo, authCache, jwtVerifier)
		signHandler := httpAdapter.NewSignHandler(signingService)
		verifyHandler := httpAdapter.NewVerifyHandler(verifyService)
		var ipExtractor *httpAdapter.ClientIPExtractor
		if parsedExtractor, ipErr := httpAdapter.NewClientIPExtractor(cfg.TrustedProxyCIDRs); ipErr != nil {
			log.Fatalf("[FATAL] Invalid TRUSTED_PROXY_CIDRS configuration: %v", ipErr)
		} else {
			ipExtractor = parsedExtractor
			verifyHandler.SetIPExtractor(ipExtractor)
		}
		documentHandler := httpAdapter.NewDocumentHandler(pgRepo, s3Adapter)

		var verifyFileLimiter, verifyCodeLimiter, signLimiter *httpAdapter.ShardedRateLimiter
		if cfg.RateLimitEnabled {
			verifyFileLimiter = httpAdapter.NewShardedRateLimiter(cfg.RateLimitVerifyFileRPM, cfg.RateLimitVerifyFileBurst)
			verifyCodeLimiter = httpAdapter.NewShardedRateLimiter(cfg.RateLimitVerifyCodeRPM, cfg.RateLimitVerifyCodeBurst)
			signLimiter = httpAdapter.NewShardedRateLimiter(cfg.RateLimitSignRPM, cfg.RateLimitSignBurst)
			defer func() {
				verifyFileLimiter.Stop()
				verifyCodeLimiter.Stop()
				signLimiter.Stop()
			}()
		}

		router := httpAdapter.NewRouter(httpAdapter.RouterConfig{
			AuthMiddleware:    authMiddleware,
			SignHandler:       signHandler,
			VerifyHandler:     verifyHandler,
			DocumentHandler:   documentHandler,
			IPExtractor:       ipExtractor,
			VerifyFileLimiter: verifyFileLimiter,
			VerifyCodeLimiter: verifyCodeLimiter,
			SignLimiter:       signLimiter,
			AllowedOrigins:    cfg.CORSAllowedOrigins,
			DevMode:           cfg.IsDevelopment(),
		})

		httpServer = &http.Server{
			Addr:              fmt.Sprintf(":%d", cfg.HTTPPort),
			Handler:           router,
			ReadHeaderTimeout: 10 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
	}

	// 8. Launch servers concurrently
	stopChan := make(chan os.Signal, 1)
	signal.Notify(stopChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("[INFO] QuickSign Crypto Engine gRPC server listening on %s", grpcListenAddr)
		if err := grpcServer.Serve(grpcListener); err != nil && err != grpc.ErrServerStopped {
			log.Fatalf("[FATAL] gRPC server terminated with error: %v", err)
		}
	}()

	if httpServer != nil {
		go func() {
			log.Printf("[INFO] QuickSign Crypto Engine REST HTTP server listening on :%d", cfg.HTTPPort)
			if cfg.IsDevelopment() {
				log.Printf("[INFO] Swagger UI available at http://localhost:%d/swagger/index.html", cfg.HTTPPort)
			}
			if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("[FATAL] HTTP REST server terminated with error: %v", err)
			}
		}()
	}

	// 9. Graceful Shutdown
	<-stopChan
	log.Println("[INFO] Shutting down QuickSign Crypto Engine services gracefully...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	grpcServer.GracefulStop()

	if httpServer != nil {
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("[ERROR] HTTP server shutdown error: %v", err)
		}
	}

	if signingService != nil {
		signingService.Close()
	}

	if authMiddleware != nil {
		authMiddleware.Close()
	}

	if pgRepo != nil {
		pgRepo.Close()
	}

	log.Println("[INFO] QuickSign Crypto Engine services stopped cleanly.")
}
