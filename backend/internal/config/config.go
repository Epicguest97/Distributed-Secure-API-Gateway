package config

import (
	"os"
	"strconv"
)

// Config holds the gateway configuration parameters.
type Config struct {
	GatewayPort int
	UpstreamURL string
	LogLevel    string
	DatabaseDSN string
	JWTSecret   string
}

// Load reads configuration from environment variables with sensible defaults.
func Load() *Config {
	port := 8000
	if p, err := strconv.Atoi(os.Getenv("GATEWAY_PORT")); err == nil {
		port = p
	}

	upstream := "http://localhost:8081"
	if u := os.Getenv("UPSTREAM_URL"); u != "" {
		upstream = u
	}

	logLevel := "info"
	if l := os.Getenv("LOG_LEVEL"); l != "" {
		logLevel = l
	}

	dsn := "host=localhost user=postgres password=postgres dbname=gateway port=5432 sslmode=disable"
	if d := os.Getenv("DATABASE_URL"); d != "" {
		dsn = d
	}

	jwtSecret := "super-secure-secret-key-change-in-production"
	if s := os.Getenv("JWT_SECRET"); s != "" {
		jwtSecret = s
	}

	return &Config{
		GatewayPort: port,
		UpstreamURL: upstream,
		LogLevel:    logLevel,
		DatabaseDSN: dsn,
		JWTSecret:   jwtSecret,
	}
}
