package grpc

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"quicksign/crypto-engine/internal/core/domain"
	"quicksign/crypto-engine/internal/core/ports"
	"quicksign/crypto-engine/pb"
)

const maxS3DeleteWorkers = 8

// CryptoGrpcServer implements the gRPC interface for CryptoEngineService.
type CryptoGrpcServer struct {
	pb.UnimplementedCryptoEngineServiceServer
	keyGenUseCase ports.KeyGenerationUseCase
	docStorage    ports.DocumentStoragePort
}

// NewCryptoGrpcServer constructs a new CryptoGrpcServer.
func NewCryptoGrpcServer(keyGenUseCase ports.KeyGenerationUseCase, docStorage ports.DocumentStoragePort) *CryptoGrpcServer {
	return &CryptoGrpcServer{
		keyGenUseCase: keyGenUseCase,
		docStorage:    docStorage,
	}
}

// GenerateCertificateKeyPair generates an asymmetric key pair, stores private key in Vault, and returns certificate metadata.
func (s *CryptoGrpcServer) GenerateCertificateKeyPair(ctx context.Context, req *pb.GenerateKeyRequest) (*pb.GenerateKeyResponse, error) {
	if req == nil {
		return &pb.GenerateKeyResponse{
			Success:      false,
			ErrorMessage: "request cannot be nil",
		}, nil
	}

	algo, err := domain.ParseAlgorithm(req.Algorithm)
	if err != nil {
		return &pb.GenerateKeyResponse{
			Success:      false,
			ErrorMessage: fmt.Sprintf("invalid algorithm '%s': %v", req.Algorithm, err),
		}, nil
	}

	meta := domain.CertificateMetadata{
		CertificateID: req.CertificateId,
		UserID:        req.UserId,
		SubjectName:   req.SubjectName,
		Algorithm:     algo,
		ValidFrom:     time.Unix(req.ValidFromUnix, 0).UTC(),
		ExpiresAt:     time.Unix(req.ExpiresAtUnix, 0).UTC(),
	}

	result, err := s.keyGenUseCase.GenerateKeyPair(ctx, meta)
	if err != nil {
		return &pb.GenerateKeyResponse{
			Success:      false,
			ErrorMessage: err.Error(),
		}, nil
	}

	return &pb.GenerateKeyResponse{
		Success:      true,
		SerialNumber: result.SerialNumber,
		PublicKeyPem: result.PublicKeyPEM,
		VaultKeyPath: result.VaultKeyPath,
	}, nil
}

// DeleteCertificateKeyPair handles compensating transaction requests to remove orphaned keys from Vault.
func (s *CryptoGrpcServer) DeleteCertificateKeyPair(ctx context.Context, req *pb.DeleteKeyRequest) (*pb.DeleteKeyResponse, error) {
	if req == nil || req.VaultKeyPath == "" {
		return &pb.DeleteKeyResponse{
			Success: false,
			Message: "vault_key_path cannot be empty",
		}, nil
	}

	err := s.keyGenUseCase.DeleteKeyPair(ctx, req.VaultKeyPath)
	if err != nil {
		return &pb.DeleteKeyResponse{
			Success: false,
			Message: fmt.Sprintf("failed to delete key: %v", err),
		}, nil
	}

	return &pb.DeleteKeyResponse{
		Success: true,
		Message: "cryptographic key successfully purged from Vault",
	}, nil
}

// DeleteSignedDocuments deletes a batch of signed PDF objects from S3 concurrently and reports
// deleted vs failed paths explicitly so the caller only updates DB rows whose S3 objects were removed.
func (s *CryptoGrpcServer) DeleteSignedDocuments(ctx context.Context, req *pb.DeleteSignedDocumentsRequest) (*pb.DeleteSignedDocumentsResponse, error) {
	if req == nil || len(req.StoragePaths) == 0 {
		return &pb.DeleteSignedDocumentsResponse{
			Success:      true,
			DeletedPaths: []string{},
			FailedPaths:  []string{},
		}, nil
	}

	if s.docStorage == nil {
		return &pb.DeleteSignedDocumentsResponse{
			Success:      false,
			FailedPaths:  append([]string(nil), req.StoragePaths...),
			ErrorMessage: "S3 document storage adapter is not configured",
		}, nil
	}

	type deleteResult struct {
		path string
		err  error
	}

	paths := req.StoragePaths
	workerCount := maxS3DeleteWorkers
	if len(paths) < workerCount {
		workerCount = len(paths)
	}

	jobs := make(chan string, len(paths))
	results := make(chan deleteResult, len(paths))

	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for storagePath := range jobs {
				trimmed := strings.TrimSpace(storagePath)
				if trimmed == "" {
					results <- deleteResult{path: storagePath, err: fmt.Errorf("empty storage path")}
					continue
				}
				err := s.docStorage.DeleteSignedDocument(ctx, trimmed)
				if err != nil {
					log.Printf("[WARN] Failed to delete S3 object '%s': %v", trimmed, err)
				}
				results <- deleteResult{path: storagePath, err: err}
			}
		}()
	}

	for _, p := range paths {
		jobs <- p
	}
	close(jobs)

	wg.Wait()
	close(results)

	deleted := make([]string, 0, len(paths))
	failed := make([]string, 0)
	for res := range results {
		if res.err == nil {
			deleted = append(deleted, res.path)
		} else {
			failed = append(failed, res.path)
		}
	}

	errMsg := ""
	if len(failed) > 0 {
		errMsg = fmt.Sprintf("failed to delete %d of %d S3 objects", len(failed), len(paths))
	}

	return &pb.DeleteSignedDocumentsResponse{
		Success:      len(failed) == 0,
		DeletedPaths: deleted,
		FailedPaths:  failed,
		ErrorMessage: errMsg,
	}, nil
}

// Ensure interface compliance at compile time.
var _ pb.CryptoEngineServiceServer = (*CryptoGrpcServer)(nil)
