package domain

import (
	"encoding/json"
	"errors"
	"strings"
)

var (
	// ErrTokenExpired indicates the JWT signature is valid but the token's exp claim has elapsed.
	ErrTokenExpired = errors.New("jwt access token has expired")

	// ErrTokenInvalid indicates a malformed, tampered, unsupported-algorithm, wrong-issuer, or subject-less JWT.
	ErrTokenInvalid = errors.New("jwt access token is invalid")

	// ErrJwksUnavailable indicates the SSO JWKS endpoint could not be reached and no cached keys are available.
	ErrJwksUnavailable = errors.New("sso jwks endpoint is unavailable")
)

// FlexibleRoleClaim handles QuickBite OpenIddict JWT role claims serialized as either a single string or []string.
type FlexibleRoleClaim []string

// UnmarshalJSON parses a JSON string or array of strings into a normalized role slice.
func (r *FlexibleRoleClaim) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*r = nil
		return nil
	}

	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		if s := strings.TrimSpace(single); s != "" {
			*r = []string{s}
		} else {
			*r = nil
		}
		return nil
	}

	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}

	cleaned := make([]string, 0, len(list))
	for _, item := range list {
		if s := strings.TrimSpace(item); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	*r = cleaned
	return nil
}

// JwtUserClaims represents cryptographically verified user identity claims extracted from an SSO access token.
type JwtUserClaims struct {
	Subject string
	Roles   FlexibleRoleClaim
}
