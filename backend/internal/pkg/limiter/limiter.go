package limiter

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// RateLimiter defines the interface for dynamic request throttle gates.
type RateLimiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, int, error)
}

// RedisRateLimiter implements a distributed sliding window rate limiter using Redis.
type RedisRateLimiter struct {
	client *redis.Client
}

// NewRedisRateLimiter creates a new RedisRateLimiter.
func NewRedisRateLimiter(client *redis.Client) *RedisRateLimiter {
	return &RedisRateLimiter{client: client}
}

// Lua script executing atomic sliding window calculations
const slidingWindowLua = `
local key = KEYS[1]
local now = tonumber(ARGV[1])
local window = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local random_val = ARGV[4]
local clear_before = now - window

-- Remove old elements outside the window
redis.call('ZREMRANGEBYSCORE', key, 0, clear_before)

-- Count remaining elements
local count = redis.call('ZCARD', key)

if count < limit then
    -- Add current request
    redis.call('ZADD', key, now, now .. "_" .. random_val)
    -- Refresh TTL
    redis.call('EXPIRE', key, math.ceil(window))
    return {1, count + 1}
else
    return {0, count}
end
`

// Allow checks if the request under the given key exceeds rate-limiting parameters.
func (r *RedisRateLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, int, error) {
	now := time.Now().UnixNano() / int64(time.Millisecond) // Millisecond precision
	windowMs := int64(window / time.Millisecond)

	// Secure random salt to prevent set value collisions
	saltBytes := make([]byte, 8)
	_, _ = rand.Read(saltBytes)
	salt := hex.EncodeToString(saltBytes)

	// Run script
	res, err := r.client.Eval(ctx, slidingWindowLua, []string{"gw:limiter:" + key}, now, windowMs, limit, salt).Result()
	if err != nil {
		return false, 0, fmt.Errorf("redis script evaluation failed: %w", err)
	}

	results, ok := res.([]interface{})
	if !ok || len(results) != 2 {
		return false, 0, fmt.Errorf("unexpected Redis script response: %v", res)
	}

	allowed := results[0].(int64) == 1
	currentCount := int(results[1].(int64))

	return allowed, currentCount, nil
}

// InMemoryRateLimiter implements a local thread-safe rate limiter for fallback and testing.
type InMemoryRateLimiter struct {
	mu     sync.Mutex
	stores map[string][]time.Time
}

// NewInMemoryRateLimiter initializes a new InMemoryRateLimiter.
func NewInMemoryRateLimiter() *InMemoryRateLimiter {
	return &InMemoryRateLimiter{
		stores: make(map[string][]time.Time),
	}
}

// Allow executes sliding window checks in local gateway memory.
func (i *InMemoryRateLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, int, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	now := time.Now()
	threshold := now.Add(-window)

	timestamps, exists := i.stores[key]
	if !exists {
		timestamps = []time.Time{}
	}

	// Clean up expired timestamps (sliding log)
	var active []time.Time
	for _, t := range timestamps {
		if t.After(threshold) {
			active = append(active, t)
		}
	}

	currentCount := len(active)
	if currentCount < limit {
		active = append(active, now)
		i.stores[key] = active
		return true, currentCount + 1, nil
	}

	i.stores[key] = active
	return false, currentCount, nil
}
