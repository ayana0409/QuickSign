package grpc

import (
	"context"
	"crypto/subtle"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// InternalAuthMetadataKey is the gRPC metadata header carrying the internal shared secret.
const InternalAuthMetadataKey = "x-internal-auth"

// NewSharedSecretUnaryInterceptor enforces constant-time shared-secret authentication on all unary gRPC calls.
// When secret is empty (local development fallback), requests are permitted without metadata checks.
func NewSharedSecretUnaryInterceptor(secret string) grpc.UnaryServerInterceptor {
	expected := []byte(strings.TrimSpace(secret))

	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		if len(expected) == 0 {
			return handler(ctx, req)
		}

		md, ok := metadata.FromIncomingContext(ctx)
		if !ok {
			return nil, status.Error(codes.Unauthenticated, "missing internal authentication metadata")
		}

		values := md.Get(InternalAuthMetadataKey)
		if len(values) == 0 || subtle.ConstantTimeCompare([]byte(values[0]), expected) != 1 {
			return nil, status.Error(codes.Unauthenticated, "invalid internal authentication credential")
		}

		return handler(ctx, req)
	}
}
