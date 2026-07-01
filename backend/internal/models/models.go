package models

import "time"

// Service represents an upstream backend destination.
type Service struct {
	ID        string    `json:"id" gorm:"primaryKey;type:uuid"`
	Name      string    `json:"name" gorm:"uniqueIndex;not null"`
	Host      string    `json:"host" gorm:"not null"`
	Port      int       `json:"port" gorm:"not null"`
	Protocol  string    `json:"protocol" gorm:"not null;default:'http'"`
	IsActive  bool      `json:"is_active" gorm:"not null;default:true"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Route represents rules to match incoming requests to a specific service.
type Route struct {
	ID              string            `json:"id" gorm:"primaryKey;type:uuid"`
	ServiceID       string            `json:"service_id" gorm:"type:uuid;index;not null"`
	Name            string            `json:"name" gorm:"uniqueIndex;not null"`
	Paths           []string          `json:"paths" gorm:"type:text;serializer:json"` // Let GORM serialize/deserialize JSON arrays
	Methods         []string          `json:"methods" gorm:"type:text;serializer:json"`
	Hosts           []string          `json:"hosts" gorm:"type:text;serializer:json"`
	Headers         map[string]string `json:"headers" gorm:"type:text;serializer:json"`
	StripPath       bool              `json:"strip_path" gorm:"not null;default:true"`
	AuthRequired    bool              `json:"auth_required" gorm:"not null;default:false"`
	AuthType        string            `json:"auth_type"`
	RateLimitLimit  int               `json:"rate_limit_limit" gorm:"not null;default:0"`   // 0 means disabled
	RateLimitWindow int               `json:"rate_limit_window" gorm:"not null;default:0"`  // in seconds
	CacheTTL        int               `json:"cache_ttl" gorm:"not null;default:0"`           // 0 means no caching; seconds
	RequiredRoles   []string          `json:"required_roles" gorm:"type:text;serializer:json"`
	RequiredScopes  []string          `json:"required_scopes" gorm:"type:text;serializer:json"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// Consumer represents an external system, partner, or user of the gateway APIs.
type Consumer struct {
	ID           string    `json:"id" gorm:"primaryKey;type:uuid"`
	Name         string    `json:"name" gorm:"not null"`
	ClientID     string    `json:"client_id" gorm:"uniqueIndex"`
	ClientSecret string    `json:"client_secret"`
	IsActive     bool      `json:"is_active" gorm:"not null;default:true"`
	Roles        []string  `json:"roles" gorm:"type:text;serializer:json"`
	Scopes       []string  `json:"scopes" gorm:"type:text;serializer:json"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	APIKeys      []APIKey  `json:"api_keys,omitempty" gorm:"foreignKey:ConsumerID;constraint:OnDelete:CASCADE"`
}

// APIKey is a credential associated with a consumer.
type APIKey struct {
	ID         string     `json:"id" gorm:"primaryKey;type:uuid"`
	ConsumerID string     `json:"consumer_id" gorm:"type:uuid;index;not null"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix" gorm:"not null"`
	HashedKey  string     `json:"hashed_key" gorm:"uniqueIndex;not null"`
	ExpiresAt  *time.Time `json:"expires_at"`
	IsRevoked  bool       `json:"is_revoked" gorm:"not null;default:false"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}
