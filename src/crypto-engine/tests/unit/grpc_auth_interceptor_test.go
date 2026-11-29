package unit_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	grpcInbound "quicksign/crypto-engine/internal/adapters/inbound/grpc"
)

func TestSharedSecretUnaryInterceptor(t *testing.T) {
	const secret = "test-shared-secret-value"
	interceptor := grpcInbound.NewSharedSecretUnaryInterceptor(secret)

	dummyHandler := func(ctx context.Context, req any) (any, error) {
		return "ok", nil
	}
	info := &grpc.UnaryServerInfo{FullMethod: "/quicksign.CryptoEngineService/GenerateCertificateKeyPair"}

	t.Run("missing metadata returns Unauthenticated", func(t *testing.T) {
		resp, err := interceptor(context.Background(), nil, info, dummyHandler)
		assert.Nil(t, resp)
		require.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("wrong secret returns Unauthenticated", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(grpcInbound.InternalAuthMetadataKey, "wrong-secret"))
		resp, err := interceptor(ctx, nil, info, dummyHandler)
		assert.Nil(t, resp)
		require.Error(t, err)
		assert.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("valid secret proceeds to handler", func(t *testing.T) {
		ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs(grpcInbound.InternalAuthMetadataKey, secret))
		resp, err := interceptor(ctx, nil, info, dummyHandler)
		require.NoError(t, err)
		assert.Equal(t, "ok", resp)
	})

	t.Run("empty secret allows local development fallback", func(t *testing.T) {
		devInterceptor := grpcInbound.NewSharedSecretUnaryInterceptor("")
		resp, err := devInterceptor(context.Background(), nil, info, dummyHandler)
		require.NoError(t, err)
		assert.Equal(t, "ok", resp)
	})
}
