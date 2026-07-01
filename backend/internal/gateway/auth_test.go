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

// helper to sign JWT tokens for test cases
func createTestJWT(subject string, roles []string, secret string, expired bool) (string, error) {
	expiration := time.Now().Add(1 * time.Hour)
	if expired {
		expiration = time.Now().Add(-1 * time.Hour)
	}

	claims := &middleware.CustomClaims{
		Roles: roles,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   subject,
			ExpiresAt: jwt.NewNumericDate(expiration),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "test-issuer",
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

func TestEndToEndControlPlaneAndAuthGateway(t *testing.T) {
	// 1. Setup in-memory SQLite database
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
		JWTSecret:   "test-secret-key-12345",
	}

	// 2. Setup Admin Control Plane Server
	adminSrv := admin.NewServer(cfg, repo)

	// 3. Register Upstream target service
	dummyBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		// Return verification headers injected by gateway
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{
			"path": "%s",
			"x-user-id": "%s",
			"x-user-roles": "%s",
			"x-consumer-id": "%s",
			"x-consumer-name": "%s"
		}`, r.URL.Path, r.Header.Get("X-User-ID"), r.Header.Get("X-User-Roles"), r.Header.Get("X-Consumer-ID"), r.Header.Get("X-Consumer-Name"))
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

	// --- A. Admin CRUD Integration Tests ---

	// Create Service
	svcPayload := fmt.Sprintf(`{"name":"user-service","host":"%s","port":%d,"protocol":"http","is_active":true}`, backendHost, backendPort)
	reqSvc := httptest.NewRequest("POST", "/api/v1/services", bytes.NewBufferString(svcPayload))
	reqSvc.Header.Set("Content-Type", "application/json")
	wSvc := httptest.NewRecorder()
	adminSrv.ServeHTTP(wSvc, reqSvc)

	if wSvc.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created service, got %d. Body: %s", wSvc.Code, wSvc.Body.String())
	}
	var createdSvc models.Service
	_ = json.Unmarshal(wSvc.Body.Bytes(), &createdSvc)

	// Create JWT Route (requires authentication)
	routeJWTPayload := fmt.Sprintf(`{
		"service_id": "%s",
		"name": "jwt-secured-route",
		"paths": ["/api/v1/users"],
		"strip_path": true,
		"auth_required": true,
		"auth_type": "jwt"
	}`, createdSvc.ID)
	reqRtJWT := httptest.NewRequest("POST", "/api/v1/routes", bytes.NewBufferString(routeJWTPayload))
	reqRtJWT.Header.Set("Content-Type", "application/json")
	wRtJWT := httptest.NewRecorder()
	adminSrv.ServeHTTP(wRtJWT, reqRtJWT)

	if wRtJWT.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created route, got %d. Body: %s", wRtJWT.Code, wRtJWT.Body.String())
	}

	// Create API Key Route (requires authentication)
	routeKeyPayload := fmt.Sprintf(`{
		"service_id": "%s",
		"name": "apikey-secured-route",
		"paths": ["/api/v1/billing"],
		"strip_path": true,
		"auth_required": true,
		"auth_type": "apikey"
	}`, createdSvc.ID)
	reqRtKey := httptest.NewRequest("POST", "/api/v1/routes", bytes.NewBufferString(routeKeyPayload))
	reqRtKey.Header.Set("Content-Type", "application/json")
	wRtKey := httptest.NewRecorder()
	adminSrv.ServeHTTP(wRtKey, reqRtKey)

	if wRtKey.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created api key route, got %d", wRtKey.Code)
	}

	// Create Consumer
	consumerPayload := `{"name":"test-client-app"}`
	reqC := httptest.NewRequest("POST", "/api/v1/consumers", bytes.NewBufferString(consumerPayload))
	reqC.Header.Set("Content-Type", "application/json")
	wC := httptest.NewRecorder()
	adminSrv.ServeHTTP(wC, reqC)

	if wC.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created consumer, got %d", wC.Code)
	}
	var createdConsumer models.Consumer
	_ = json.Unmarshal(wC.Body.Bytes(), &createdConsumer)

	// Issue API Key for Consumer
	reqKeyIssue := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/consumers/%s/keys", createdConsumer.ID), bytes.NewBufferString(`{"name":"dev-key"}`))
	wKeyIssue := httptest.NewRecorder()
	adminSrv.ServeHTTP(wKeyIssue, reqKeyIssue)

	if wKeyIssue.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created API key, got %d", wKeyIssue.Code)
	}
	var keyResponse map[string]interface{}
	_ = json.Unmarshal(wKeyIssue.Body.Bytes(), &keyResponse)
	plainAPIKey := keyResponse["plain_key"].(string)
	apiKeyID := keyResponse["id"].(string)

	// --- B. Gateway Authentication / Reverse Proxy Integration Tests ---

	// Instantiate Gateway Engine pointing to database
	engine, err := NewEngine(cfg, repo)
	if err != nil {
		t.Fatalf("failed to create gateway engine: %v", err)
	}

	// Trigger initial routing table synchronization
	if err := engine.SyncRoutes(); err != nil {
		t.Fatalf("failed routing synchronization: %v", err)
	}

	// Test JWT authentication flow
	t.Run("JWT Auth Valid token", func(t *testing.T) {
		validToken, _ := createTestJWT("user-456", []string{"developer", "admin"}, cfg.JWTSecret, false)
		req := httptest.NewRequest("GET", "/api/v1/users/profile", nil)
		req.Header.Set("Authorization", "Bearer "+validToken)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected 200 OK, got %d, body: %s", w.Code, w.Body.String())
		}
		var resp map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)

		if resp["x-user-id"] != "user-456" {
			t.Errorf("expected header X-User-ID to be user-456, got %v", resp["x-user-id"])
		}
		if resp["x-user-roles"] != "developer,admin" {
			t.Errorf("expected header X-User-Roles to be developer,admin, got %v", resp["x-user-roles"])
		}
		if resp["path"] != "/profile" {
			t.Errorf("expected stripped backend path /profile, got %v", resp["path"])
		}
	})

	t.Run("JWT Auth Expired token", func(t *testing.T) {
		expiredToken, _ := createTestJWT("user-456", []string{"developer"}, cfg.JWTSecret, true)
		req := httptest.NewRequest("GET", "/api/v1/users/profile", nil)
		req.Header.Set("Authorization", "Bearer "+expiredToken)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized for expired JWT, got %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "expired") {
			t.Errorf("expected expired error message, got %s", w.Body.String())
		}
	})

	t.Run("JWT Auth Invalid signature token", func(t *testing.T) {
		badToken, _ := createTestJWT("user-456", []string{"developer"}, "different-key-hash", false)
		req := httptest.NewRequest("GET", "/api/v1/users/profile", nil)
		req.Header.Set("Authorization", "Bearer "+badToken)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized for bad signature JWT, got %d", w.Code)
		}
	})

	t.Run("JWT Auth Missing token", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/v1/users/profile", nil)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized for missing JWT, got %d", w.Code)
		}
	})

	// Test API Key authentication flow
	t.Run("API Key Auth Valid Key", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/v1/billing/history", nil)
		req.Header.Set("X-API-Key", plainAPIKey)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("expected 200 OK, got %d, body: %s", w.Code, w.Body.String())
		}
		var resp map[string]interface{}
		_ = json.Unmarshal(w.Body.Bytes(), &resp)

		if resp["x-consumer-id"] != createdConsumer.ID {
			t.Errorf("expected X-Consumer-ID header to match consumer, got %v", resp["x-consumer-id"])
		}
		if resp["x-consumer-name"] != "test-client-app" {
			t.Errorf("expected X-Consumer-Name header to be test-client-app, got %v", resp["x-consumer-name"])
		}
		if resp["path"] != "/history" {
			t.Errorf("expected stripped path /history, got %v", resp["path"])
		}
	})

	t.Run("API Key Auth Invalid Key", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/api/v1/billing/history", nil)
		req.Header.Set("X-API-Key", "gw_bad_key_value_12345")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized for invalid API Key, got %d", w.Code)
		}
	})

	t.Run("API Key Auth Revoked Key", func(t *testing.T) {
		// Revoke the key
		reqRevoke := httptest.NewRequest("DELETE", fmt.Sprintf("/api/v1/keys/%s", apiKeyID), nil)
		wRevoke := httptest.NewRecorder()
		adminSrv.ServeHTTP(wRevoke, reqRevoke)

		if wRevoke.Code != http.StatusNoContent {
			t.Fatalf("expected 204 No Content for key revocation, got %d", wRevoke.Code)
		}

		// Re-request using the revoked key
		req := httptest.NewRequest("GET", "/api/v1/billing/history", nil)
		req.Header.Set("X-API-Key", plainAPIKey)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Errorf("expected 401 Unauthorized for revoked API key, got %d", w.Code)
		}
	})
}
