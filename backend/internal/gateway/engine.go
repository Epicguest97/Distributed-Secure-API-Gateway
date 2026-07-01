package gateway

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/redis/go-redis/v9"

	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/logger"
	"github.com/mehul/distributed-api-gateway/internal/metrics"
	"github.com/mehul/distributed-api-gateway/internal/middleware"
	"github.com/mehul/distributed-api-gateway/internal/models"
	"github.com/mehul/distributed-api-gateway/internal/pkg/cache"
	"github.com/mehul/distributed-api-gateway/internal/pkg/limiter"
	"github.com/mehul/distributed-api-gateway/internal/pkg/proxy"
	"github.com/mehul/distributed-api-gateway/internal/pkg/rbac"
	"github.com/mehul/distributed-api-gateway/internal/repository"
)

// Engine orchestrates the full gateway request lifecycle.
type Engine struct {
	config       *config.Config
	repo         *repository.Repository
	router       *Router
	proxyCache   map[string]*proxy.ReverseProxy
	proxyCacheMu sync.RWMutex
	auth         *middleware.AuthManager
	limiter      limiter.RateLimiter
	respCache    cache.ResponseCache
	accessLogger *logger.Logger
}

// NewEngine initializes all gateway dependencies.
func NewEngine(cfg *config.Config, repo *repository.Repository) (*Engine, error) {
	var rLimit limiter.RateLimiter
	var respCache cache.ResponseCache

	if cfg.RedisURL != "" {
		rClient := redis.NewClient(&redis.Options{
			Addr:        cfg.RedisURL,
			DialTimeout: 2 * time.Second,
		})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := rClient.Ping(ctx).Err(); err == nil {
			log.Printf("Connected to Redis at %s. Distributed rate limiting and caching active.", cfg.RedisURL)
			rLimit = limiter.NewRedisRateLimiter(rClient)
			respCache = cache.NewRedisResponseCache(rClient)
		} else {
			log.Printf("Warning: Redis failed (%v). Falling back to in-memory.", err)
			rLimit = limiter.NewInMemoryRateLimiter()
			respCache = cache.NewInMemoryResponseCache()
		}
	} else {
		log.Println("RedisURL not configured. Local in-memory rate limiting and caching active.")
		rLimit = limiter.NewInMemoryRateLimiter()
		respCache = cache.NewInMemoryResponseCache()
	}

	return &Engine{
		config:       cfg,
		repo:         repo,
		router:       NewRouter(),
		proxyCache:   make(map[string]*proxy.ReverseProxy),
		auth:         middleware.NewAuthManager(cfg, repo),
		limiter:      rLimit,
		respCache:    respCache,
		accessLogger: logger.New(nil), // writes to stdout
	}, nil
}

func (e *Engine) GetRouter() *Router { return e.router }

func (e *Engine) getOrCreateProxy(svc *models.Service) (*proxy.ReverseProxy, error) {
	e.proxyCacheMu.RLock()
	prx, exists := e.proxyCache[svc.ID]
	e.proxyCacheMu.RUnlock()
	if exists {
		return prx, nil
	}
	e.proxyCacheMu.Lock()
	defer e.proxyCacheMu.Unlock()
	if prx, exists = e.proxyCache[svc.ID]; exists {
		return prx, nil
	}
	targetURL := fmt.Sprintf("%s://%s:%d", svc.Protocol, svc.Host, svc.Port)
	prx, err := proxy.NewReverseProxy(targetURL)
	if err != nil {
		return nil, err
	}
	e.proxyCache[svc.ID] = prx
	return prx, nil
}

func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Track active connections
	metrics.ActiveConnections.Inc()
	defer metrics.ActiveConnections.Dec()

	start := time.Now()

	// Assign / propagate request ID
	reqID := r.Header.Get("X-Request-ID")
	if reqID == "" {
		reqID = uuid.New().String()
	}
	r.Header.Set("X-Request-ID", reqID)
	w.Header().Set("X-Request-ID", reqID)

	// Diagnostics endpoints — no metrics/logging overhead
	switch r.URL.Path {
	case "/healthz":
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"healthy"}`))
		return
	case "/ping":
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("pong"))
		return
	case "/metrics":
		promhttp.Handler().ServeHTTP(w, r)
		return
	}

	// Wrap ResponseWriter to capture status code for metrics/logging
	rec := newResponseRecorder(w)
	routeName := ""
	serviceName := ""
	cacheResult := ""

	defer func() {
		latencyMs := time.Since(start).Milliseconds()
		status := strconv.Itoa(rec.status)

		// Prometheus metrics
		metrics.RequestsTotal.WithLabelValues(r.Method, routeName, status).Inc()
		metrics.RequestDuration.WithLabelValues(r.Method, routeName).Observe(time.Since(start).Seconds())

		// Structured access log
		ip := r.RemoteAddr
		if idx := strings.LastIndex(ip, ":"); idx != -1 {
			ip = ip[:idx]
		}
		e.accessLogger.Log(&logger.AccessLog{
			RequestID:   reqID,
			ClientIP:    ip,
			Method:      r.Method,
			Path:        r.URL.Path,
			StatusCode:  rec.status,
			LatencyMS:   latencyMs,
			Route:       routeName,
			Service:     serviceName,
			UserAgent:   r.UserAgent(),
			CacheResult: cacheResult,
		})
	}()

	// Route match
	rt, svc, matched := e.router.Match(r)
	if !matched {
		writeJSON(rec, http.StatusNotFound, `{"error":"No matching route found"}`)
		return
	}
	routeName = rt.Name
	serviceName = svc.Name

	// Auth + RBAC
	var clientRoles, clientScopes []string
	if rt.AuthRequired {
		switch strings.ToLower(rt.AuthType) {
		case "jwt":
			claims, err := e.auth.ValidateJWTRequest(r)
			if err != nil {
				writeJSON(rec, http.StatusUnauthorized, fmt.Sprintf(`{"error":"Unauthorized: %s"}`, err.Error()))
				return
			}
			clientRoles, clientScopes = claims.Roles, claims.Scopes
			r.Header.Set("X-User-ID", claims.Subject)
			r.Header.Set("X-User-Issuer", claims.Issuer)
			r.Header.Set("X-User-Roles", strings.Join(claims.Roles, ","))
			r.Header.Set("X-User-Scopes", strings.Join(claims.Scopes, ","))
		case "apikey":
			consumer, err := e.auth.ValidateAPIKeyRequest(r)
			if err != nil {
				writeJSON(rec, http.StatusUnauthorized, fmt.Sprintf(`{"error":"Unauthorized: %s"}`, err.Error()))
				return
			}
			clientRoles, clientScopes = consumer.Roles, consumer.Scopes
			r.Header.Set("X-Consumer-ID", consumer.ID)
			r.Header.Set("X-Consumer-Name", consumer.Name)
		}
		if !rbac.Authorize(clientRoles, rt.RequiredRoles, clientScopes, rt.RequiredScopes) {
			writeJSON(rec, http.StatusForbidden, `{"error":"Forbidden: Insufficient roles or scopes"}`)
			return
		}
	}

	// Rate limiting
	if rt.RateLimitLimit > 0 && rt.RateLimitWindow > 0 {
		limitKey := e.buildRateLimitKey(r, rt)
		ctx, cancel := context.WithTimeout(r.Context(), 1*time.Second)
		defer cancel()
		allowed, current, err := e.limiter.Allow(ctx, limitKey, rt.RateLimitLimit, time.Duration(rt.RateLimitWindow)*time.Second)
		if err != nil {
			log.Printf("Rate limiter error: %v", err)
		} else if !allowed {
			metrics.RateLimitExceeded.WithLabelValues(rt.Name).Inc()
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rt.RateLimitLimit))
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.Itoa(rt.RateLimitWindow))
			writeJSON(rec, http.StatusTooManyRequests, `{"error":"Too Many Requests: Rate limit exceeded"}`)
			return
		} else {
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(rt.RateLimitLimit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(rt.RateLimitLimit-current))
		}
	}

	// Cache lookup
	cacheKey := ""
	if rt.CacheTTL > 0 && cache.IsCacheable(r) && !cache.ShouldBypass(r) {
		cacheKey = cache.BuildCacheKey(r)
		ctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
		defer cancel()
		if cached, ok := e.respCache.Get(ctx, cacheKey); ok {
			cacheResult = "HIT"
			metrics.CacheHits.WithLabelValues(rt.Name, "hit").Inc()
			for k, vals := range cached.Headers {
				for _, v := range vals {
					w.Header().Add(k, v)
				}
			}
			w.Header().Set("X-Cache", "HIT")
			rec.WriteHeader(cached.StatusCode)
			_, _ = rec.ResponseWriter.Write(cached.Body)
			return
		}
		cacheResult = "MISS"
		metrics.CacheHits.WithLabelValues(rt.Name, "miss").Inc()
		w.Header().Set("X-Cache", "MISS")
	}

	// Path stripping
	if rt.StripPath {
		matchedPrefix := ""
		for _, p := range rt.Paths {
			if p == "/" || r.URL.Path == p || strings.HasPrefix(r.URL.Path, p+"/") {
				if len(p) > len(matchedPrefix) {
					matchedPrefix = p
				}
			}
		}
		if matchedPrefix != "" && matchedPrefix != "/" {
			r.URL.Path = strings.TrimPrefix(r.URL.Path, matchedPrefix)
			if !strings.HasPrefix(r.URL.Path, "/") {
				r.URL.Path = "/" + r.URL.Path
			}
		}
	}

	// Reverse proxy
	prx, err := e.getOrCreateProxy(svc)
	if err != nil {
		log.Printf("Proxy error for service %s: %v", svc.Name, err)
		writeJSON(rec, http.StatusInternalServerError, `{"error":"Gateway configuration error"}`)
		return
	}

	if cacheKey != "" {
		// Capture for caching
		capRec := newResponseRecorder(w)
		prx.ServeHTTP(capRec, r)
		rec.status = capRec.status
		if capRec.status >= 200 && capRec.status < 400 {
			cached := &cache.CachedResponse{
				StatusCode: capRec.status,
				Headers:    capRec.header,
				Body:       capRec.body.Bytes(),
			}
			ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			defer cancel()
			if err := e.respCache.Set(ctx, cacheKey, cached, time.Duration(rt.CacheTTL)*time.Second); err != nil {
				log.Printf("Cache store error: %v", err)
			}
		}
	} else {
		prx.ServeHTTP(rec, r)
	}
}

func (e *Engine) buildRateLimitKey(r *http.Request, rt *models.Route) string {
	if rt.AuthRequired {
		if strings.ToLower(rt.AuthType) == "jwt" {
			return "user:" + r.Header.Get("X-User-ID") + ":" + rt.ID
		}
		return "consumer:" + r.Header.Get("X-Consumer-ID") + ":" + rt.ID
	}
	ip := r.RemoteAddr
	if idx := strings.LastIndex(ip, ":"); idx != -1 {
		ip = ip[:idx]
	}
	return "ip:" + ip + ":" + rt.ID
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// responseRecorder captures status code and body for caching and metrics.
type responseRecorder struct {
	http.ResponseWriter
	status int
	header http.Header
	body   bytes.Buffer
}

func newResponseRecorder(w http.ResponseWriter) *responseRecorder {
	return &responseRecorder{
		ResponseWriter: w,
		status:         http.StatusOK,
		header:         make(http.Header),
	}
}

func (r *responseRecorder) Header() http.Header { return r.ResponseWriter.Header() }

func (r *responseRecorder) WriteHeader(status int) {
	r.status = status
	for k, v := range r.ResponseWriter.Header() {
		r.header[k] = v
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(b []byte) (int, error) {
	r.body.Write(b)
	return r.ResponseWriter.Write(b)
}

var _ io.Writer = (*responseRecorder)(nil)

// Start runs the HTTP server.
func (e *Engine) Start() error {
	addr := ":" + strconv.Itoa(e.config.GatewayPort)
	log.Printf("Gateway starting on %s", addr)
	return http.ListenAndServe(addr, e)
}
