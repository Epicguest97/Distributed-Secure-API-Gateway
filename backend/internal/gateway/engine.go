package gateway

import (
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/middleware"
	"github.com/mehul/distributed-api-gateway/internal/models"
	"github.com/mehul/distributed-api-gateway/internal/pkg/proxy"
	"github.com/mehul/distributed-api-gateway/internal/repository"
)

// Engine orchestrates the gateway's server lifecycles, routing, and proxies.
type Engine struct {
	config       *config.Config
	repo         *repository.Repository
	router       *Router
	proxyCache   map[string]*proxy.ReverseProxy
	proxyCacheMu sync.RWMutex
	auth         *middleware.AuthManager
}

// NewEngine initializes a new Gateway engine.
func NewEngine(cfg *config.Config, repo *repository.Repository) (*Engine, error) {
	return &Engine{
		config:     cfg,
		repo:       repo,
		router:     NewRouter(),
		proxyCache: make(map[string]*proxy.ReverseProxy),
		auth:       middleware.NewAuthManager(cfg, repo),
	}, nil
}

// GetRouter returns the engine's internal router (useful for configuration updates).
func (e *Engine) GetRouter() *Router {
	return e.router
}

// getOrCreateProxy retrieves or instantiates a reverse proxy for the given service.
func (e *Engine) getOrCreateProxy(svc *models.Service) (*proxy.ReverseProxy, error) {
	e.proxyCacheMu.RLock()
	prx, exists := e.proxyCache[svc.ID]
	e.proxyCacheMu.RUnlock()

	if exists {
		return prx, nil
	}

	e.proxyCacheMu.Lock()
	defer e.proxyCacheMu.Unlock()

	// Double check
	if prx, exists = e.proxyCache[svc.ID]; exists {
		return prx, nil
	}

	// Format upstream target URL
	targetURL := fmt.Sprintf("%s://%s:%d", svc.Protocol, svc.Host, svc.Port)
	prx, err := proxy.NewReverseProxy(targetURL)
	if err != nil {
		return nil, err
	}

	e.proxyCache[svc.ID] = prx
	return prx, nil
}

// ServeHTTP handles all incoming gateway requests.
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 1. Diagnostic endpoints
	switch r.URL.Path {
	case "/healthz":
		e.handleHealthz(w, r)
		return
	case "/ping":
		e.handlePing(w, r)
		return
	}

	// 2. Dynamic Route matching
	rt, svc, matched := e.router.Match(r)
	if !matched {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"No matching route found"}`))
		return
	}

	// 3. Authentication Checks
	if rt.AuthRequired {
		switch strings.ToLower(rt.AuthType) {
		case "jwt":
			claims, err := e.auth.ValidateJWTRequest(r)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(fmt.Sprintf(`{"error":"Unauthorized: %s"}`, err.Error())))
				return
			}
			// Inject identity contexts
			r.Header.Set("X-User-ID", claims.Subject)
			r.Header.Set("X-User-Issuer", claims.Issuer)
			r.Header.Set("X-User-Roles", strings.Join(claims.Roles, ","))
		case "apikey":
			consumer, err := e.auth.ValidateAPIKeyRequest(r)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(fmt.Sprintf(`{"error":"Unauthorized: %s"}`, err.Error())))
				return
			}
			// Inject consumer contexts
			r.Header.Set("X-Consumer-ID", consumer.ID)
			r.Header.Set("X-Consumer-Name", consumer.Name)
		}
	}

	// 4. Path stripping (if enabled on route)
	if rt.StripPath {
		matchedPrefix := ""
		for _, p := range rt.Paths {
			// Select the longest matched prefix in the route matching the request path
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

	// 5. Retrieve or create reverse proxy for target service
	prx, err := e.getOrCreateProxy(svc)
	if err != nil {
		log.Printf("Failed to resolve proxy for service %s: %v", svc.Name, err)
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"Gateway configuration error"}`))
		return
	}

	// 6. Forward request to backend service
	prx.ServeHTTP(w, r)
}

func (e *Engine) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"healthy"}`))
}

func (e *Engine) handlePing(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("pong"))
}

// Start runs the HTTP server listening on the configured port.
func (e *Engine) Start() error {
	addr := ":" + strconv.Itoa(e.config.GatewayPort)
	log.Printf("Gateway starting on %s, default fallback upstream: %s", addr, e.config.UpstreamURL)
	return http.ListenAndServe(addr, e)
}
