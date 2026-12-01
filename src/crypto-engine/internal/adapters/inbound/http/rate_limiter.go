package http

import (
	"hash/fnv"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	defaultShardCount      = 64
	defaultBucketIdleTTL   = 10 * time.Minute
	defaultCleanupInterval = 2 * time.Minute
)

type tokenBucket struct {
	tokens     float64
	lastRefill time.Time
	lastSeen   time.Time
}

type rateLimitShard struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
}

// ShardedRateLimiter implements a high-performance, in-memory IP-partitioned token bucket
// rate limiter using 64 FNV-1a shards to minimize lock contention under concurrent traffic.
type ShardedRateLimiter struct {
	shards          [defaultShardCount]rateLimitShard
	ratePerSecond   float64
	burst           int
	limitPerMinute  int
	stopChan        chan struct{}
	stopOnce        sync.Once
	wg              sync.WaitGroup
}

// NewShardedRateLimiter creates a new 64-shard token bucket rate limiter and starts
// a background sweeper to evict idle IP buckets.
func NewShardedRateLimiter(requestsPerMinute, burst int) *ShardedRateLimiter {
	if requestsPerMinute <= 0 {
		requestsPerMinute = 60
	}
	if burst <= 0 {
		burst = 1
	}

	rl := &ShardedRateLimiter{
		ratePerSecond:  float64(requestsPerMinute) / 60.0,
		burst:          burst,
		limitPerMinute: requestsPerMinute,
		stopChan:       make(chan struct{}),
	}

	for i := range rl.shards {
		rl.shards[i].buckets = make(map[string]*tokenBucket)
	}

	rl.wg.Add(1)
	go rl.cleanupLoop()

	return rl
}

// Allow consumes 1 token for the given partition key (e.g. "verify-file:203.0.113.5").
// Returns whether the request is allowed, remaining tokens, and retry-after seconds when rejected.
func (rl *ShardedRateLimiter) Allow(key string) (allowed bool, remaining int, retryAfterSeconds int) {
	if rl == nil {
		return true, 0, 0
	}

	now := time.Now()
	shard := rl.shardFor(key)

	shard.mu.Lock()
	defer shard.mu.Unlock()

	bucket, exists := shard.buckets[key]
	if !exists {
		bucket = &tokenBucket{
			tokens:     float64(rl.burst),
			lastRefill: now,
			lastSeen:   now,
		}
		shard.buckets[key] = bucket
	}

	elapsed := now.Sub(bucket.lastRefill).Seconds()
	if elapsed > 0 {
		bucket.tokens = math.Min(float64(rl.burst), bucket.tokens+elapsed*rl.ratePerSecond)
		bucket.lastRefill = now
	}
	bucket.lastSeen = now

	if bucket.tokens >= 1.0 {
		bucket.tokens -= 1.0
		return true, int(math.Floor(bucket.tokens)), 0
	}

	deficit := 1.0 - bucket.tokens
	waitSeconds := int(math.Ceil(deficit / rl.ratePerSecond))
	if waitSeconds < 1 {
		waitSeconds = 1
	}
	return false, 0, waitSeconds
}

// Stop terminates the background cleanup goroutine cleanly during graceful shutdown.
func (rl *ShardedRateLimiter) Stop() {
	if rl == nil {
		return
	}
	rl.stopOnce.Do(func() {
		close(rl.stopChan)
		rl.wg.Wait()
	})
}

func (rl *ShardedRateLimiter) shardFor(key string) *rateLimitShard {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	idx := h.Sum32() & (defaultShardCount - 1)
	return &rl.shards[idx]
}

func (rl *ShardedRateLimiter) cleanupLoop() {
	defer rl.wg.Done()
	ticker := time.NewTicker(defaultCleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-rl.stopChan:
			return
		case now := <-ticker.C:
			rl.evictExpired(now)
		}
	}
}

func (rl *ShardedRateLimiter) evictExpired(now time.Time) {
	for i := range rl.shards {
		shard := &rl.shards[i]
		shard.mu.Lock()
		for k, b := range shard.buckets {
			if now.Sub(b.lastSeen) > defaultBucketIdleTTL {
				delete(shard.buckets, k)
			}
		}
		shard.mu.Unlock()
	}
}

// RateLimitMiddleware wraps an http.HandlerFunc with IP-partitioned rate limiting for a specific bucket.
func RateLimitMiddleware(bucket string, limiter *ShardedRateLimiter, ipExtractor *ClientIPExtractor, next http.HandlerFunc) http.HandlerFunc {
	if limiter == nil {
		return next
	}

	return func(w http.ResponseWriter, r *http.Request) {
		clientIP := ipExtractor.Extract(r)
		if clientIP == "" {
			clientIP = "unknown"
		}

		allowed, remaining, retryAfter := limiter.Allow(bucket + ":" + clientIP)
		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limiter.limitPerMinute))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))

		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			WriteError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Too many requests. Please wait a moment and try again.", nil)
			return
		}

		next(w, r)
	}
}
