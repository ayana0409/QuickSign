package redis

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuildApiKeyCacheKey_MatchesDotNetPrefix(t *testing.T) {
	const hash = "0123456789abcdef"
	assert.Equal(t, "qs_key:", apiKeyCachePrefix)
	assert.Equal(t, "qs_key:0123456789abcdef", BuildApiKeyCacheKey(hash))
}
