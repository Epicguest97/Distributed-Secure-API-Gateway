package middleware

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/models"
	"github.com/mehul/distributed-api-gateway/internal/repository"
)

// AuthManager coordinates JWT and API Key validations.
type AuthManager struct {
	config *config.Config
	repo   *repository.Repository
}

// NewAuthManager initializes a new AuthManager.
func NewAuthManager(cfg *config.Config, repo *repository.Repository) *AuthManager {
	return &AuthManager{
		config: cfg,
		repo:   repo,
	}
}

// CustomClaims represents JWT payload claims.
type CustomClaims struct {
	Roles  []string `json:"roles,omitempty"`
	Scopes []string `json:"scopes,omitempty"`
	jwt.RegisteredClaims
}

// ValidateJWTRequest checks for a valid Bearer token and returns claims.
func (a *AuthManager) ValidateJWTRequest(r *http.Request) (*CustomClaims, error) {
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		return nil, errors.New("missing authorization header")
	}

	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
		return nil, errors.New("invalid authorization header format")
	}

	tokenString := parts[1]
	claims := &CustomClaims{}

	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		// Validate signature algorithm is HMAC
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(a.config.JWTSecret), nil
	})

	if err != nil || !token.Valid {
		return nil, fmt.Errorf("invalid token: %w", err)
	}

	return claims, nil
}

// ValidateAPIKeyRequest checks for a valid X-API-Key and returns the associated Consumer.
func (a *AuthManager) ValidateAPIKeyRequest(r *http.Request) (*models.Consumer, error) {
	apiKeyVal := r.Header.Get("X-API-Key")
	if apiKeyVal == "" {
		return nil, errors.New("missing X-API-Key header")
	}

	// Compute SHA-256 hash of the API key
	hasher := sha256.New()
	hasher.Write([]byte(apiKeyVal))
	hashedKey := hex.EncodeToString(hasher.Sum(nil))

	// Fetch from database
	apiKey, err := a.repo.GetAPIKeyByHashed(hashedKey)
	if err != nil {
		return nil, errors.New("invalid API key")
	}

	// Verify expiration
	if apiKey.ExpiresAt != nil && time.Now().After(*apiKey.ExpiresAt) {
		return nil, errors.New("API key expired")
	}

	// Fetch consumer to check status
	consumer, err := a.repo.GetConsumerByID(apiKey.ConsumerID)
	if err != nil {
		return nil, errors.New("associated consumer not found")
	}

	if !consumer.IsActive {
		return nil, errors.New("consumer account is inactive")
	}

	return consumer, nil
}
