package cache

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// CachedResponse holds the full HTTP response payload.
type CachedResponse struct {
	StatusCode int
	Headers    map[string][]string
	Body       []byte
}

// ResponseCache handles reading and writing cached HTTP responses.
type ResponseCache interface {
	Get(ctx context.Context, key string) (*CachedResponse, bool)
	Set(ctx context.Context, key string, resp *CachedResponse, ttl time.Duration) error
	Delete(ctx context.Context, keyPattern string) error
}

// RedisResponseCache implements ResponseCache using Redis.
type RedisResponseCache struct {
	client *redis.Client
}

// NewRedisResponseCache creates a new RedisResponseCache.
func NewRedisResponseCache(client *redis.Client) *RedisResponseCache {
	return &RedisResponseCache{client: client}
}

// Get retrieves a cached response from Redis.
func (c *RedisResponseCache) Get(ctx context.Context, key string) (*CachedResponse, bool) {
	data, err := c.client.Get(ctx, key).Bytes()
	if err != nil {
		return nil, false
	}

	var resp CachedResponse
	if err := decodeGob(data, &resp); err != nil {
		return nil, false
	}
	return &resp, true
}

// Set stores a response in Redis with a TTL.
func (c *RedisResponseCache) Set(ctx context.Context, key string, resp *CachedResponse, ttl time.Duration) error {
	data, err := encodeGob(resp)
	if err != nil {
		return err
	}
	return c.client.Set(ctx, key, data, ttl).Err()
}

// Delete removes keys by exact key (Redis doesn't support wildcard scan-delete in basic client easily).
func (c *RedisResponseCache) Delete(ctx context.Context, keyPattern string) error {
	return c.client.Del(ctx, keyPattern).Err()
}

// InMemoryResponseCache is a simple thread-safe in-memory cache for testing/fallback.
type InMemoryResponseCache struct {
	store map[string]*inMemoryEntry
	mu    sync.RWMutex
}

type inMemoryEntry struct {
	resp      *CachedResponse
	expiresAt time.Time
}

// NewInMemoryResponseCache creates a new InMemoryResponseCache.
func NewInMemoryResponseCache() *InMemoryResponseCache {
	return &InMemoryResponseCache{
		store: make(map[string]*inMemoryEntry),
	}
}

// Get retrieves an unexpired cache entry.
func (c *InMemoryResponseCache) Get(_ context.Context, key string) (*CachedResponse, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	entry, ok := c.store[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, false
	}
	return entry.resp, true
}

// Set stores an entry with TTL.
func (c *InMemoryResponseCache) Set(_ context.Context, key string, resp *CachedResponse, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store[key] = &inMemoryEntry{resp: resp, expiresAt: time.Now().Add(ttl)}
	return nil
}

// Delete removes an exact key entry.
func (c *InMemoryResponseCache) Delete(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.store, key)
	return nil
}

// BuildCacheKey generates a deterministic cache key from the request.
func BuildCacheKey(r *http.Request) string {
	method := r.Method
	host := r.Host
	path := r.URL.Path

	// Sort query params for determinism
	q := r.URL.Query()
	params := make([]string, 0, len(q))
	for k, vals := range q {
		sort.Strings(vals)
		params = append(params, fmt.Sprintf("%s=%s", k, strings.Join(vals, ",")))
	}
	sort.Strings(params)
	query := strings.Join(params, "&")

	raw := fmt.Sprintf("%s|%s|%s|%s", method, host, path, query)
	hash := sha256.Sum256([]byte(raw))
	return fmt.Sprintf("gw:cache:%x", hash)
}

// IsCacheable returns true for idempotent methods that may be cached.
func IsCacheable(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}

// ShouldBypass returns true if request opts out of caching.
func ShouldBypass(r *http.Request) bool {
	cc := r.Header.Get("Cache-Control")
	return strings.Contains(cc, "no-cache") || strings.Contains(cc, "no-store") || r.Header.Get("Pragma") == "no-cache"
}
