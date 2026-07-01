package gateway

import (
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/mehul/distributed-api-gateway/internal/models"
)

// routeMapping associates a route with its destination service.
type routeMapping struct {
	Route   *models.Route
	Service *models.Service
}

// Router handles HTTP request routing matching rules.
type Router struct {
	mu       sync.RWMutex
	mappings []routeMapping
}

// NewRouter initializes a new Router instance.
func NewRouter() *Router {
	return &Router{
		mappings: make([]routeMapping, 0),
	}
}

// UpdateRoutes atomic swaps or rebuilds the routing table, sorting by path length descending.
func (r *Router) UpdateRoutes(routes []*models.Route, services map[string]*models.Service) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var newMappings []routeMapping
	for _, rt := range routes {
		svc, exists := services[rt.ServiceID]
		if !exists || !svc.IsActive {
			continue
		}
		newMappings = append(newMappings, routeMapping{
			Route:   rt,
			Service: svc,
		})
	}

	// Sort mappings so that longer path prefixes are checked first (longest match wins)
	sort.Slice(newMappings, func(i, j int) bool {
		// We'll base this on the maximum length of any path prefix in the route
		maxLenI := getMaxPathLength(newMappings[i].Route.Paths)
		maxLenJ := getMaxPathLength(newMappings[j].Route.Paths)
		return maxLenI > maxLenJ
	})

	r.mappings = newMappings
}

func getMaxPathLength(paths []string) int {
	maxLen := 0
	for _, p := range paths {
		if len(p) > maxLen {
			maxLen = len(p)
		}
	}
	return maxLen
}

// Match evaluates the incoming request against all registered routes.
// Returns the matched Route, Service, and a boolean indicating if a match was found.
func (r *Router) Match(req *http.Request) (*models.Route, *models.Service, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, mapping := range r.mappings {
		rt := mapping.Route

		// 1. Match Host (if hosts are specified)
		if len(rt.Hosts) > 0 {
			hostMatched := false
			reqHost := req.Host
			// Remove port if present
			if idx := strings.Index(reqHost, ":"); idx != -1 {
				reqHost = reqHost[:idx]
			}
			for _, h := range rt.Hosts {
				if h == reqHost {
					hostMatched = true
					break
				}
			}
			if !hostMatched {
				continue
			}
		}

		// 2. Match HTTP Method (if methods are specified)
		if len(rt.Methods) > 0 {
			methodMatched := false
			for _, m := range rt.Methods {
				if strings.ToUpper(m) == req.Method {
					methodMatched = true
					break
				}
			}
			if !methodMatched {
				continue
			}
		}

		// 3. Match Request Headers (if custom headers are specified)
		if len(rt.Headers) > 0 {
			headersMatched := true
			for k, v := range rt.Headers {
				if req.Header.Get(k) != v {
					headersMatched = false
					break
				}
			}
			if !headersMatched {
				continue
			}
		}

		// 4. Match Path prefix
		pathMatched := false
		reqPath := req.URL.Path
		for _, p := range rt.Paths {
			// Ensure matching prefix boundaries, e.g. /users matches /users or /users/profile but not /users-list
			if p == "/" || reqPath == p || strings.HasPrefix(reqPath, p+"/") {
				pathMatched = true
				break
			}
		}

		if pathMatched {
			return rt, mapping.Service, true
		}
	}

	return nil, nil, false
}
