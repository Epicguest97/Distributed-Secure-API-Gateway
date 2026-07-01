# Distributed Secure API Gateway

A production-grade cloud-native API Gateway written in Go — built as a lightweight combination of Kong, NGINX, Envoy, and AWS API Gateway.

## Architecture

```
Client → [Gateway Data Plane] → Backend Services
              │
              ├── JWT / API Key / OAuth2 Authentication
              ├── RBAC Role + Scope Authorization
              ├── Distributed Redis Rate Limiting (Sliding Window)
              ├── Response Caching (Redis / In-Memory)
              ├── Dynamic Routing (path, host, method, headers)
              ├── Reverse Proxy (httputil.ReverseProxy)
              ├── Prometheus Metrics + Structured JSON Logging
              └── /metrics endpoint (Prometheus scrape target)

Admin API → [Control Plane] → PostgreSQL / Redis
              │
              ├── CRUD Services, Routes, Consumers
              ├── API Key Issuance & Revocation
              └── Redis Pub/Sub Config Hot-Reload
```

## Quick Start (Docker Compose)

```bash
cp .env.example .env
# Edit .env to set JWT_SECRET and any other values

docker compose up --build
```

Services exposed:
| Service          | Port  | Description                          |
|------------------|-------|--------------------------------------|
| Gateway          | 8000  | API Gateway (data plane)             |
| Admin API        | 8080  | Control Plane REST API               |
| Prometheus       | 9090  | Metrics scraper                      |
| Echo Backend     | 3000  | Demo upstream backend service        |

## Local Development (without Docker)

**Requirements:** Go 1.21+, PostgreSQL 15+, Redis 7+

```bash
cd backend
export DATABASE_URL="host=localhost user=postgres password=postgres dbname=gateway port=5432 sslmode=disable"
export REDIS_URL="localhost:6379"
export JWT_SECRET="my-dev-secret"

# Run Gateway
go run ./cmd/gateway

# Run Admin API (separate terminal)
go run ./cmd/admin
```

## API Reference

### Services
```
GET    /api/v1/services         List all services
POST   /api/v1/services         Register a new upstream service
GET    /api/v1/services/:id     Get service details
PUT    /api/v1/services/:id     Update service
DELETE /api/v1/services/:id     Delete service
```

### Routes
```
GET    /api/v1/routes           List all routes
POST   /api/v1/routes           Create a route
GET    /api/v1/routes/:id       Get route details
PUT    /api/v1/routes/:id       Update route
DELETE /api/v1/routes/:id       Delete route
```

### Consumers & API Keys
```
GET    /api/v1/consumers        List consumers
POST   /api/v1/consumers        Create a consumer
POST   /api/v1/consumers/:id/keys  Issue an API key
GET    /api/v1/consumers/:id/keys  List consumer keys
DELETE /api/v1/keys/:id         Revoke an API key
```

## Route Configuration Example

```json
POST /api/v1/routes
{
  "service_id": "<uuid>",
  "name": "user-service-route",
  "paths": ["/api/v1/users"],
  "methods": ["GET", "POST"],
  "strip_path": true,
  "auth_required": true,
  "auth_type": "jwt",
  "required_roles": ["developer"],
  "required_scopes": ["read:users"],
  "rate_limit_limit": 1000,
  "rate_limit_window": 60,
  "cache_ttl": 30
}
```

## Kubernetes Deployment

```bash
# Apply all manifests
kubectl apply -f deployments/kubernetes/gateway.yaml

# Check pods
kubectl get pods -n api-gateway

# View logs
kubectl logs -n api-gateway -l app=gateway -f
```

## Milestones Implemented

| # | Milestone                          | Status |
|---|-----------------------------------|--------|
| 1 | Reverse Proxy                      | ✅     |
| 2 | Dynamic Routing Engine             | ✅     |
| 3 | Database & Control Plane APIs      | ✅     |
| 4 | JWT & API Key Authentication       | ✅     |
| 5 | Distributed Redis Rate Limiting    | ✅     |
| 6 | RBAC Authorization                 | ✅     |
| 7 | Response Caching                   | ✅     |
| 8 | Load Balancing & Health Checks     | ✅     |
| 9 | Circuit Breaker & Resilience       | ✅     |
|10 | Prometheus Metrics & Logging       | ✅     |
|11 | Admin Dashboard UI                 | 🔜     |
|12 | Docker & Kubernetes Deployment     | ✅     |

## Tech Stack

- **Language**: Go 1.21+
- **Framework**: Gin (Admin API), net/http (Gateway)
- **Auth**: golang-jwt/jwt, SHA-256 API Key hashing
- **Database**: PostgreSQL via GORM (SQLite for testing)
- **Cache & Rate Limiting**: Redis 7+ (go-redis/v9)
- **Metrics**: Prometheus (client_golang)
- **Deployment**: Docker, Docker Compose, Kubernetes (NGINX Ingress, HPA)
