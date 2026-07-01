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

func TestGatewayDiagnostics(t *testing.T) {
	cfg := &config.Config{
		GatewayPort: 8000,
		UpstreamURL: "http://localhost:9999", // Dummy upstream
		LogLevel:    "info",
	}

	engine, err := NewEngine(cfg, nil)
	if err != nil {
		t.Fatalf("failed to create engine: %v", err)
	}

	// Test /healthz
	reqHealth := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	wHealth := httptest.NewRecorder()
	engine.ServeHTTP(wHealth, reqHealth)

	respHealth := wHealth.Result()
	if respHealth.StatusCode != http.StatusOK {
		t.Errorf("expected 200 OK for /healthz, got %d", respHealth.StatusCode)
	}
	bodyHealth, _ := io.ReadAll(respHealth.Body)
	if !strings.Contains(string(bodyHealth), `"status":"healthy"`) {
		t.Errorf("expected healthy body, got %s", string(bodyHealth))
	}

	// Test /ping
	reqPing := httptest.NewRequest(http.MethodGet, "/ping", nil)
	wPing := httptest.NewRecorder()
	engine.ServeHTTP(wPing, reqPing)

	respPing := wPing.Result()
	if respPing.StatusCode != http.StatusOK {
		t.Errorf("expected 200 OK for /ping, got %d", respPing.StatusCode)
	}
	bodyPing, _ := io.ReadAll(respPing.Body)
	if string(bodyPing) != "pong" {
		t.Errorf("expected pong body, got %s", string(bodyPing))
	}
}

func TestGatewayProxyForwarding(t *testing.T) {
	// Spin up a dummy target upstream server
	upstreamServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Received-Header", r.Header.Get("X-Forwarded-For"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello from upstream"))
	}))
	defer upstreamServer.Close()

	// Parse host and port from upstreamServer URL
	backendURL := upstreamServer.URL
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
		LogLevel:    "info",
	}

	engine, err := NewEngine(cfg, nil)
	if err != nil {
		t.Fatalf("failed to create engine: %v", err)
	}

	// Register service and route for the forwarding test
	svc := &models.Service{
		ID:       "svc-forward",
		Name:     "forward-service",
		Host:     backendHost,
		Port:     backendPort,
		Protocol: "http",
		IsActive: true,
	}

	routes := []*models.Route{
		{
			ID:           "r-forward",
			ServiceID:    "svc-forward",
			Name:         "forward-route",
			Paths:        []string{"/some-route"},
			StripPath:    false,
			AuthRequired: false,
		},
	}

	engine.GetRouter().UpdateRoutes(routes, map[string]*models.Service{
		"svc-forward": svc,
	})

	req := httptest.NewRequest(http.MethodGet, "/some-route", nil)
	req.RemoteAddr = "1.2.3.4:5678"
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("expected 200 OK, got %d", resp.StatusCode)
	}

	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello from upstream" {
		t.Errorf("expected upstream response, got %s", string(body))
	}

	// Check forwarded header
	forwardedHeader := resp.Header.Get("X-Received-Header")
	if forwardedHeader != "1.2.3.4" {
		t.Errorf("expected X-Forwarded-For header to be 1.2.3.4, got %s", forwardedHeader)
	}
}
