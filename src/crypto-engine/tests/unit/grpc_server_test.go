package unit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	grpcAdapter "quicksign/crypto-engine/internal/adapters/inbound/grpc"
	"quicksign/crypto-engine/pb"
)

func TestCryptoGrpcServer_DeleteSignedDocuments_AllSucceeded(t *testing.T) {
	storage := newMockS3Storage()
	storage.objects["quicksign/signed/u1/DOC-1.pdf"] = []byte("pdf-1")
	storage.objects["quicksign/signed/u1/DOC-2.pdf"] = []byte("pdf-2")

	srv := grpcAdapter.NewCryptoGrpcServer(nil, storage)

	resp, err := srv.DeleteSignedDocuments(context.Background(), &pb.DeleteSignedDocumentsRequest{
		StoragePaths: []string{
			"quicksign/signed/u1/DOC-1.pdf",
			"quicksign/signed/u1/DOC-2.pdf",
			// Non-existent object must be treated as idempotent success
			"quicksign/signed/u1/DOC-MISSING.pdf",
		},
	})

	require.NoError(t, err)
	assert.True(t, resp.Success)
	assert.Empty(t, resp.FailedPaths)
	assert.ElementsMatch(t, []string{
		"quicksign/signed/u1/DOC-1.pdf",
		"quicksign/signed/u1/DOC-2.pdf",
		"quicksign/signed/u1/DOC-MISSING.pdf",
	}, resp.DeletedPaths)
	assert.Empty(t, storage.objects)
}

func TestCryptoGrpcServer_DeleteSignedDocuments_PartialFailure(t *testing.T) {
	storage := newMockS3Storage()
	storage.objects["quicksign/signed/u1/DOC-OK.pdf"] = []byte("pdf-ok")
	storage.objects["quicksign/signed/u1/DOC-FAIL.pdf"] = []byte("pdf-fail")
	storage.deleteErrors["quicksign/signed/u1/DOC-FAIL.pdf"] = errors.New("S3 503 unavailable")

	srv := grpcAdapter.NewCryptoGrpcServer(nil, storage)

	resp, err := srv.DeleteSignedDocuments(context.Background(), &pb.DeleteSignedDocumentsRequest{
		StoragePaths: []string{
			"quicksign/signed/u1/DOC-OK.pdf",
			"quicksign/signed/u1/DOC-FAIL.pdf",
		},
	})

	require.NoError(t, err)
	assert.False(t, resp.Success)
	assert.Equal(t, []string{"quicksign/signed/u1/DOC-OK.pdf"}, resp.DeletedPaths)
	assert.Equal(t, []string{"quicksign/signed/u1/DOC-FAIL.pdf"}, resp.FailedPaths)
	assert.NotEmpty(t, resp.ErrorMessage)
	_, okExists := storage.objects["quicksign/signed/u1/DOC-OK.pdf"]
	assert.False(t, okExists)
	_, failExists := storage.objects["quicksign/signed/u1/DOC-FAIL.pdf"]
	assert.True(t, failExists)
}

func TestCryptoGrpcServer_DeleteSignedDocuments_StorageNotConfigured(t *testing.T) {
	srv := grpcAdapter.NewCryptoGrpcServer(nil, nil)

	resp, err := srv.DeleteSignedDocuments(context.Background(), &pb.DeleteSignedDocumentsRequest{
		StoragePaths: []string{"quicksign/signed/u1/DOC-1.pdf"},
	})

	require.NoError(t, err)
	assert.False(t, resp.Success)
	assert.Empty(t, resp.DeletedPaths)
	assert.Equal(t, []string{"quicksign/signed/u1/DOC-1.pdf"}, resp.FailedPaths)
	assert.Contains(t, resp.ErrorMessage, "not configured")
}
