package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/mehul/distributed-api-gateway/internal/admin"
	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/database"
	"github.com/mehul/distributed-api-gateway/internal/middleware"
	"github.com/mehul/distributed-api-gateway/internal/models"
	"github.com/mehul/distributed-api-gateway/internal/repository"
)

// helper to sign JWT tokens with roles/scopes for RBAC tests
func createTestJWTRBAC(subject string, roles, scopes []string, secret string) (string, error) {
	claims := &middleware.CustomClaims{
		Roles:  roles,
		Scopes: scopes,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(1 * time.Hour)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "test-issuer",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

func TestGatewayRBACAndRateLimiting(t *testing.T) {
	// 1. Setup Database
	_, db, err := database.Connect("file::memory:?cache=shared")
	if err != nil {
		t.Fatalf("Failed to initialize test DB: %v", err)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatalf("Failed migrations: %v", err)
	}

	repo := repository.NewRepository(db)
	cfg := &config.Config{
		GatewayPort: 8000,
		DatabaseDSN: "file::memory:?cache=shared",
		JWTSecret:   "test-secret-key-rbac-limit",
	}

	// Setup Admin Control Plane API
	adminSrv := admin.NewServer(cfg, repo)

	// Register dummy backend target
	dummyBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("backend success"))
	}))
	defer dummyBackend.Close()

	// Parse host & port
	backendURL := dummyBackend.URL
	backendHost := "127.0.0.1"
	backendPort := 80
	if strings.Contains(backendURL, "http://") {
		parts := strings.Split(strings.TrimPrefix(backendURL, "http://"), ":")
		backendHost = parts[0]
		backendPort, _ = strconv.Atoi(parts[1])
	}

	// CRUD Create Service
	svcPayload := fmt.Sprintf(`{"name":"test-service","host":"%s","port":%d,"protocol":"http","is_active":true}`, backendHost, backendPort)
	reqSvc := httptest.NewRequest("POST", "/api/v1/services", bytes.NewBufferString(svcPayload))
	reqSvc.Header.Set("Content-Type", "application/json")
	wSvc := httptest.NewRecorder()
	adminSrv.ServeHTTP(wSvc, reqSvc)
	var createdSvc models.Service
	_ = json.Unmarshal(wSvc.Body.Bytes(), &createdSvc)

	// CRUD Create Route requiring roles ["admin"] and scopes ["write:data"]
	rbacRoutePayload := fmt.Sprintf(`{
		"service_id": "%s",
		"name": "rbac-secured-route",
		"paths": ["/api/v1/admin"],
		"strip_path": true,
		"auth_required": true,
		"auth_type": "jwt",
		"required_roles": ["admin"],
		"required_scopes": ["write:data"]
	}`, createdSvc.ID)
	reqRtRBAC := httptest.NewRequest("POST", "/api/v1/routes", bytes.NewBufferString(rbacRoutePayload))
	reqRtRBAC.Header.Set("Content-Type", "application/json")
	wRtRBAC := httptest.NewRecorder()
	adminSrv.ServeHTTP(wRtRBAC, reqRtRBAC)

	// CRUD Create Route with rate limiting limit: 3 requests, window: 60s
	rateRoutePayload := fmt.Sprintf(`{
		"service_id": "%s",
		"name": "rate-secured-route",
		"paths": ["/api/v1/limited"],
		"strip_path": true,
		"auth_required": false,
		"rate_limit_limit": 3,
		"rate_limit_window": 60
	}`, createdSvc.ID)
	reqRtRate := httptest.NewRequest("POST", "/api/v1/routes", bytes.NewBufferString(rateRoutePayload))
	reqRtRate.Header.Set("Content-Type", "application/json")
	wRtRate := httptest.NewRecorder()
	adminSrv.ServeHTTP(wRtRate, reqRtRate)

	// Instantiate Gateway Engine
	engine, err := NewEngine(cfg, repo)
	if err != nil {
		t.Fatalf("failed to create engine: %v", err)
	}

	// Sync routes
	if err := engine.SyncRoutes(); err != nil {
		t.Fatalf("sync failed: %v", err)
	}

	// --- A. RBAC Tests ---

	t.Run("RBAC Authorized User", func(t *testing.T) {
		token, _ := createTestJWTRBAC("admin-user", []string{"admin"}, []string{"write:data"}, cfg.JWTSecret)
		req := httptest.NewRequest("GET", "/api/v1/admin/dashboard", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected 200 OK, got %d, body: %s", w.Code, w.Body.String())
		}
	})

	t.Run("RBAC Missing Roles", func(t *testing.T) {
		token, _ := createTestJWTRBAC("poor-user", []string{"user"}, []string{"write:data"}, cfg.JWTSecret)
		req := httptest.NewRequest("GET", "/api/v1/admin/dashboard", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("expected 403 Forbidden for missing roles, got %d", w.Code)
		}
	})

	t.Run("RBAC Missing Scopes", func(t *testing.T) {
		token, _ := createTestJWTRBAC("admin-user", []string{"admin"}, []string{"read:data"}, cfg.JWTSecret)
		req := httptest.NewRequest("GET", "/api/v1/admin/dashboard", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("expected 403 Forbidden for missing scopes, got %d", w.Code)
		}
	})

	// --- B. Rate Limiting Tests ---

	t.Run("Rate Limiting Window Enforced", func(t *testing.T) {
		// Target route allows 3 requests.
		for i := 1; i <= 3; i++ {
			req := httptest.NewRequest("GET", "/api/v1/limited/status", nil)
			req.RemoteAddr = "1.1.1.1:1234"
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)

			if w.Code != http.StatusOK {
				t.Fatalf("expected 200 OK for request %d, got %d", i, w.Code)
			}

			// Validate rate limiting response headers
			limit := w.Header().Get("X-RateLimit-Limit")
			remaining := w.Header().Get("X-RateLimit-Remaining")

			if limit != "3" {
				t.Errorf("expected limit header to be 3, got %s", limit)
			}
			expectedRemaining := strconv.Itoa(3 - i)
			if remaining != expectedRemaining {
				t.Errorf("expected remaining header to be %s, got %s", expectedRemaining, remaining)
			}
		}

		// 4th request must return 429 Too Many Requests
		req4 := httptest.NewRequest("GET", "/api/v1/limited/status", nil)
		req4.RemoteAddr = "1.1.1.1:1234"
		w4 := httptest.NewRecorder()
		engine.ServeHTTP(w4, req4)

		if w4.Code != http.StatusTooManyRequests {
			t.Errorf("expected 429 Too Many Requests, got %d, body: %s", w4.Code, w4.Body.String())
		}
		if remaining := w4.Header().Get("X-RateLimit-Remaining"); remaining != "0" {
			t.Errorf("expected remaining header to be 0 for rate-limited request, got %s", remaining)
		}
		if reset := w4.Header().Get("X-RateLimit-Reset"); reset != "60" {
			t.Errorf("expected reset header to be 60, got %s", reset)
		}

		// Different client IP should succeed (isolation test)
		reqOther := httptest.NewRequest("GET", "/api/v1/limited/status", nil)
		reqOther.RemoteAddr = "2.2.2.2:1234"
		wOther := httptest.NewRecorder()
		engine.ServeHTTP(wOther, reqOther)

		if wOther.Code != http.StatusOK {
			t.Errorf("expected 200 OK for request from different IP, got %d", wOther.Code)
		}
		if remaining := wOther.Header().Get("X-RateLimit-Remaining"); remaining != "2" {
			t.Errorf("expected remaining header for separate client IP to be 2, got %s", remaining)
		}
	})
}
