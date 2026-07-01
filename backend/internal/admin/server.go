package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/models"
	"github.com/mehul/distributed-api-gateway/internal/repository"
)

type Server struct {
	config *config.Config
	repo   *repository.Repository
	engine *gin.Engine
}

func NewServer(cfg *config.Config, repo *repository.Repository) *Server {
	// Setup gin
	gin.SetMode(gin.ReleaseMode)
	if cfg.LogLevel == "debug" {
		gin.SetMode(gin.DebugMode)
	}

	r := gin.Default()
	s := &Server{
		config: cfg,
		repo:   repo,
		engine: r,
	}

	s.setupRoutes()
	return s
}

func (s *Server) setupRoutes() {
	v1 := s.engine.Group("/api/v1")
	{
		// Services CRUD
		v1.GET("/services", s.listServices)
		v1.POST("/services", s.createService)
		v1.GET("/services/:id", s.getService)
		v1.PUT("/services/:id", s.updateService)
		v1.DELETE("/services/:id", s.deleteService)

		// Routes CRUD
		v1.GET("/routes", s.listRoutes)
		v1.POST("/routes", s.createRoute)
		v1.GET("/routes/:id", s.getRoute)
		v1.PUT("/routes/:id", s.updateRoute)
		v1.DELETE("/routes/:id", s.deleteRoute)

		// Consumers CRUD
		v1.GET("/consumers", s.listConsumers)
		v1.POST("/consumers", s.createConsumer)
		v1.GET("/consumers/:id", s.getConsumer)
		v1.PUT("/consumers/:id", s.updateConsumer)
		v1.DELETE("/consumers/:id", s.deleteConsumer)

		// API Keys Management
		v1.POST("/consumers/:id/keys", s.createAPIKey)
		v1.GET("/consumers/:id/keys", s.listAPIKeys)
		v1.DELETE("/keys/:id", s.revokeAPIKey)
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.engine.ServeHTTP(w, r)
}

// --- Services Handlers ---

func (s *Server) listServices(c *gin.Context) {
	svcs, err := s.repo.GetServices()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, svcs)
}

func (s *Server) createService(c *gin.Context) {
	var svc models.Service
	if err := c.ShouldBindJSON(&svc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	svc.ID = uuid.New().String()
	svc.CreatedAt = time.Now()
	svc.UpdatedAt = time.Now()

	if err := s.repo.CreateService(&svc); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, svc)
}

func (s *Server) getService(c *gin.Context) {
	id := c.Param("id")
	svc, err := s.repo.GetServiceByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Service not found"})
		return
	}
	c.JSON(http.StatusOK, svc)
}

func (s *Server) updateService(c *gin.Context) {
	id := c.Param("id")
	existing, err := s.repo.GetServiceByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Service not found"})
		return
	}

	var update models.Service
	if err := c.ShouldBindJSON(&update); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	existing.Name = update.Name
	existing.Host = update.Host
	existing.Port = update.Port
	existing.Protocol = update.Protocol
	existing.IsActive = update.IsActive
	existing.UpdatedAt = time.Now()

	if err := s.repo.UpdateService(existing); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, existing)
}

func (s *Server) deleteService(c *gin.Context) {
	id := c.Param("id")
	if err := s.repo.DeleteService(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// --- Routes Handlers ---

func (s *Server) listRoutes(c *gin.Context) {
	rts, err := s.repo.GetRoutes()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, rts)
}

func (s *Server) createRoute(c *gin.Context) {
	var rt models.Route
	if err := c.ShouldBindJSON(&rt); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Verify service exists
	if _, err := s.repo.GetServiceByID(rt.ServiceID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "associated service not found"})
		return
	}

	rt.ID = uuid.New().String()
	rt.CreatedAt = time.Now()
	rt.UpdatedAt = time.Now()

	if err := s.repo.CreateRoute(&rt); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, rt)
}

func (s *Server) getRoute(c *gin.Context) {
	id := c.Param("id")
	rt, err := s.repo.GetRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Route not found"})
		return
	}
	c.JSON(http.StatusOK, rt)
}

func (s *Server) updateRoute(c *gin.Context) {
	id := c.Param("id")
	existing, err := s.repo.GetRouteByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Route not found"})
		return
	}

	var update models.Route
	if err := c.ShouldBindJSON(&update); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Verify service exists
	if _, err := s.repo.GetServiceByID(update.ServiceID); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "associated service not found"})
		return
	}

	existing.ServiceID = update.ServiceID
	existing.Name = update.Name
	existing.Paths = update.Paths
	existing.Methods = update.Methods
	existing.Hosts = update.Hosts
	existing.Headers = update.Headers
	existing.StripPath = update.StripPath
	existing.AuthRequired = update.AuthRequired
	existing.AuthType = update.AuthType
	existing.RateLimitLimit = update.RateLimitLimit
	existing.RateLimitWindow = update.RateLimitWindow
	existing.RequiredRoles = update.RequiredRoles
	existing.RequiredScopes = update.RequiredScopes
	existing.UpdatedAt = time.Now()

	if err := s.repo.UpdateRoute(existing); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, existing)
}

func (s *Server) deleteRoute(c *gin.Context) {
	id := c.Param("id")
	if err := s.repo.DeleteRoute(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// --- Consumers Handlers ---

func (s *Server) listConsumers(c *gin.Context) {
	consumers, err := s.repo.GetConsumers()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, consumers)
}

func (s *Server) createConsumer(c *gin.Context) {
	var consumer models.Consumer
	if err := c.ShouldBindJSON(&consumer); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	consumer.ID = uuid.New().String()
	if consumer.ClientID == "" {
		consumer.ClientID = hex.EncodeToString(makeUUIDBytes()) // client credentials fallback
	}
	consumer.CreatedAt = time.Now()
	consumer.UpdatedAt = time.Now()

	if err := s.repo.CreateConsumer(&consumer); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, consumer)
}

func (s *Server) getConsumer(c *gin.Context) {
	id := c.Param("id")
	consumer, err := s.repo.GetConsumerByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Consumer not found"})
		return
	}
	c.JSON(http.StatusOK, consumer)
}

func (s *Server) updateConsumer(c *gin.Context) {
	id := c.Param("id")
	existing, err := s.repo.GetConsumerByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Consumer not found"})
		return
	}

	var update models.Consumer
	if err := c.ShouldBindJSON(&update); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	existing.Name = update.Name
	existing.ClientID = update.ClientID
	existing.ClientSecret = update.ClientSecret
	existing.IsActive = update.IsActive
	existing.Roles = update.Roles
	existing.Scopes = update.Scopes
	existing.UpdatedAt = time.Now()

	if err := s.repo.UpdateConsumer(existing); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, existing)
}

func (s *Server) deleteConsumer(c *gin.Context) {
	id := c.Param("id")
	if err := s.repo.DeleteConsumer(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// --- API Keys Management Handlers ---

type apiKeyCreateRequest struct {
	Name      string `json:"name"`
	ExpiresIn int64  `json:"expires_in"` // Seconds from now, optional
}

func (s *Server) createAPIKey(c *gin.Context) {
	id := c.Param("id")
	// Verify consumer exists
	_, err := s.repo.GetConsumerByID(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Consumer not found"})
		return
	}

	var req apiKeyCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		// optional body, so ignore binding errors
	}

	plainKey, hashedKey, err := generateAPIKey("gw_")
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate key"})
		return
	}

	var expiresAt *time.Time
	if req.ExpiresIn > 0 {
		exp := time.Now().Add(time.Duration(req.ExpiresIn) * time.Second)
		expiresAt = &exp
	}

	keyName := req.Name
	if keyName == "" {
		keyName = "Default Key"
	}

	apiKey := &models.APIKey{
		ID:         uuid.New().String(),
		ConsumerID: id,
		Name:       keyName,
		KeyPrefix:  plainKey[:10], // first 10 characters (e.g. "gw_abcdefgh")
		HashedKey:  hashedKey,
		ExpiresAt:  expiresAt,
		IsRevoked:  false,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}

	if err := s.repo.CreateAPIKey(apiKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Output plain key ONLY ONCE during creation
	c.JSON(http.StatusCreated, gin.H{
		"id":          apiKey.ID,
		"consumer_id": apiKey.ConsumerID,
		"name":        apiKey.Name,
		"key_prefix":  apiKey.KeyPrefix,
		"plain_key":   plainKey,
		"expires_at":  apiKey.ExpiresAt,
		"created_at":  apiKey.CreatedAt,
	})
}

func (s *Server) listAPIKeys(c *gin.Context) {
	id := c.Param("id")
	keys, err := s.repo.GetAPIKeysByConsumer(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, keys)
}

func (s *Server) revokeAPIKey(c *gin.Context) {
	id := c.Param("id")
	if err := s.repo.RevokeAPIKey(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

// --- Helpers ---

func makeUUIDBytes() []byte {
	bytes := make([]byte, 16)
	_, _ = rand.Read(bytes)
	return bytes
}

func generateAPIKey(prefix string) (string, string, error) {
	bytes := make([]byte, 20)
	if _, err := rand.Read(bytes); err != nil {
		return "", "", err
	}
	entropy := hex.EncodeToString(bytes)
	plainKey := prefix + entropy

	hasher := sha256.New()
	hasher.Write([]byte(plainKey))
	hashedKey := hex.EncodeToString(hasher.Sum(nil))

	return plainKey, hashedKey, nil
}
