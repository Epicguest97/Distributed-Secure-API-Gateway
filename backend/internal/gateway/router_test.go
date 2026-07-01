package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/models"
)

func TestRouterMatchingRules(t *testing.T) {
	router := NewRouter()

	svc1 := &models.Service{ID: "svc-1", Name: "user-service", Host: "users.internal", Port: 80, Protocol: "http", IsActive: true}
	svc2 := &models.Service{ID: "svc-2", Name: "billing-service", Host: "billing.internal", Port: 80, Protocol: "http", IsActive: true}
	svc3 := &models.Service{ID: "svc-3", Name: "billing-post-only", Host: "billing.internal", Port: 80, Protocol: "http", IsActive: true}

	routes := []*models.Route{
		{
			ID:        "r-1",
			ServiceID: "svc-1",
			Name:      "users-route",
			Paths:     []string{"/users"},
		},
		{
			ID:        "r-2",
			ServiceID: "svc-2",
			Name:      "billing-route",
			Paths:     []string{"/billing"},
			Methods:   []string{"GET"},
		},
		{
			ID:        "r-3",
			ServiceID: "svc-3",
			Name:      "billing-post-route",
			Paths:     []string{"/billing"},
			Methods:   []string{"POST"},
			Headers:   map[string]string{"X-Special-Client": "true"},
		},
		{
			ID:        "r-4",
			ServiceID: "svc-1",
			Name:      "users-profile-route",
			Paths:     []string{"/users/profile"},
		},
	}

	services := map[string]*models.Service{
		"svc-1": svc1,
		"svc-2": svc2,
		"svc-3": svc3,
	}

	router.UpdateRoutes(routes, services)

	// Test case 1: Basic Path match
	req1 := httptest.NewRequest("GET", "/users/list", nil)
	rt, svc, matched := router.Match(req1)
	if !matched || svc.ID != "svc-1" || rt.ID != "r-1" {
		t.Errorf("Expected match for /users/list to svc-1, got matched=%v, svc=%+v", matched, svc)
	}

	// Test case 2: Longest prefix match wins (/users/profile vs /users)
	req2 := httptest.NewRequest("GET", "/users/profile/details", nil)
	rt, svc, matched = router.Match(req2)
	if !matched || svc.ID != "svc-1" || rt.ID != "r-4" {
		t.Errorf("Expected match for /users/profile/details to r-4 (longest prefix), got matched=%v, rt.ID=%s", matched, rt.ID)
	}

	// Test case 3: HTTP Method match
	req3 := httptest.NewRequest("GET", "/billing", nil)
	rt, svc, matched = router.Match(req3)
	if !matched || svc.ID != "svc-2" || rt.ID != "r-2" {
		t.Errorf("Expected match for GET /billing to r-2, got matched=%v, rt.ID=%s", matched, rt.ID)
	}

	// Test case 4: HTTP Method mismatch
	req4 := httptest.NewRequest("POST", "/billing", nil)
	_, _, matched = router.Match(req4)
	if matched {
		// Should not match r-3 because header is missing, nor r-2 because method is GET
		t.Errorf("Expected POST /billing without special header to fail matching")
	}

	// Test case 5: Header match + Method match
	req5 := httptest.NewRequest("POST", "/billing", nil)
	req5.Header.Set("X-Special-Client", "true")
	rt, svc, matched = router.Match(req5)
	if !matched || svc.ID != "svc-3" || rt.ID != "r-3" {
		t.Errorf("Expected match for POST /billing with header to r-3, got matched=%v, rt.ID=%s", matched, rt.ID)
	}
}

func TestEngineDynamicRoutingAndPathStripping(t *testing.T) {
	// Start a dummy backend server for testing routing outcomes
	dummyBackend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("backend path: " + r.URL.Path))
	}))
	defer dummyBackend.Close()

	// Parse host and port from dummy backend
	backendURL := dummyBackend.URL
	backendHost := "127.0.0.1"
	backendPort := 80
	if strings.Contains(backendURL, "http://") {
		parts := strings.Split(strings.TrimPrefix(backendURL, "http://"), ":")
		backendHost = parts[0]
		backendPort, _ = strconv.Atoi(parts[1])
	}

	cfg := &config.Config{
		GatewayPort: 8000,
		UpstreamURL: "http://localhost:9999", // Fallback (should not be reached)
	}

	engine, err := NewEngine(cfg, nil)
	if err != nil {
		t.Fatalf("failed to build engine: %v", err)
	}

	svc := &models.Service{
		ID:       "svc-backend",
		Name:     "backend-service",
		Host:     backendHost,
		Port:     backendPort,
		Protocol: "http",
		IsActive: true,
	}

	routes := []*models.Route{
		{
			ID:           "r-stripped",
			ServiceID:    "svc-backend",
			Name:         "stripped-route",
			Paths:        []string{"/api/v1"},
			StripPath:    true,
			AuthRequired: false,
		},
		{
			ID:           "r-not-stripped",
			ServiceID:    "svc-backend",
			Name:         "not-stripped-route",
			Paths:        []string{"/legacy"},
			StripPath:    false,
			AuthRequired: false,
		},
	}

	engine.GetRouter().UpdateRoutes(routes, map[string]*models.Service{
		"svc-backend": svc,
	})

	// Test Case A: Route with StripPath = true
	reqA := httptest.NewRequest("GET", "/api/v1/users/list", nil)
	wA := httptest.NewRecorder()
	engine.ServeHTTP(wA, reqA)

	respA := wA.Result()
	bodyA, _ := io.ReadAll(respA.Body)
	if string(bodyA) != "backend path: /users/list" {
		t.Errorf("Expected stripped path /users/list, got %s", string(bodyA))
	}

	// Test Case B: Route with StripPath = false
	reqB := httptest.NewRequest("GET", "/legacy/users/list", nil)
	wB := httptest.NewRecorder()
	engine.ServeHTTP(wB, reqB)

	respB := wB.Result()
	bodyB, _ := io.ReadAll(respB.Body)
	if string(bodyB) != "backend path: /legacy/users/list" {
		t.Errorf("Expected full path /legacy/users/list, got %s", string(bodyB))
	}
}
