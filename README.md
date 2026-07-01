# Implementation Plan - Distributed Secure API Gateway

This document details the system design, repository layout, database schema, subsystem specifications, request lifecycle, deployment design, development roadmap, and prerequisites for building a production-grade Distributed Secure API Gateway in Go.

---

## 1. Overall Architecture

The Distributed Secure API Gateway is split into two primary planes to decouple traffic processing from control operations:

1. **Data Plane (Gateway Nodes)**: Responsible for intercepting client requests, applying high-performance security policies, validating authentication credentials, checking rate limits, performing caching lookups, load balancing, proxying to backend services, and exporting metrics/logs.
2. **Control Plane (Admin API & Dashboard)**: Responsible for managing configuration (routes, services, API keys, rate limits, RBAC permissions, and plugins) and writing them to the database. It propagates configuration changes to the Data Plane via database polling or Redis Pub/Sub event broadcasting.

### Architectural Diagram
```mermaid
graph TD
    Client[Client Browser/App] -->|HTTPS/gRPC| Gateway[Gateway Nodes - Data Plane]
    Gateway -->|Cache Lookup / Rate Limit| Redis[(Redis Cluster)]
    Gateway -->|Validate / Proxy| Backends[Backend Services A/B/C]
    
    Admin[Admin/Operator] -->|HTTPS| ControlPlane[Admin API & Dashboard - Control Plane]
    ControlPlane -->|Read/Write Config| DB[(PostgreSQL)]
    ControlPlane -->|Publish Config Updates| Redis
    Gateway -.->|Subscribe to Config Updates| Redis
    Gateway -.->|Log Events| Logs[(Loki / Elastic / stdout)]
    Gateway -.->|Export Metrics| Prometheus[(Prometheus)]
    Prometheus --> Grafana[Grafana Dashboard]
```

### Communication & Data Flow
*   **External-to-Internal**: Clients communicate with Gateway nodes using HTTPS (REST) or HTTP/2 (gRPC). Gateway nodes act as reverse proxies, translating and forwarding requests to upstream service backends.
*   **Inter-Node Synchronization**: Rate-limiting counters, circuit-breaker states, and cached responses are shared across distributed Gateway nodes via a centralized Redis cluster to ensure consistency.
*   **Configuration Propagation**: Configuration is written to PostgreSQL by the Control Plane. An event is published to Redis Pub/Sub, signaling the Gateway nodes to refresh their in-memory routing tables and policy rules.
*   **Observability**: Gateway nodes expose `/metrics` endpoints scraped by Prometheus. Logs are output as structured JSON to stdout for log shippers (e.g., FluentBit or Vector) to aggregate.

### Distributed Deployment & Scalability
*   **Horizontal Scalability**: Gateway nodes are stateless and can be scaled horizontally behind an L4 Load Balancer (such as AWS NLB or a round-robin DNS setup).
*   **Fault Tolerance**: If Redis is temporarily unreachable, the gateway downgrades gracefully to local in-memory caching and local fixed-window rate limiting.

---

## 2. Repository Structure

```
/
├── backend/
│   ├── cmd/
│   │   ├── gateway/            # Entry point for the Data Plane gateway service
│   │   │   └── main.go
│   │   └── admin/              # Entry point for the Control Plane Admin API
│   │       └── main.go
│   ├── internal/               # Private application code
│   │   ├── admin/              # Admin API controllers and business logic
│   │   ├── config/             # Configuration parsing (env, yaml)
│   │   ├── database/           # PostgreSQL connection management & migrations
│   │   ├── gateway/            # Gateway core engine
│   │   │   ├── engine.go       # Orchestrates request lifecycle
│   │   │   └── router.go       # Custom dynamic router
│   │   ├── middleware/         # Gateway execution chain components
│   │   │   ├── auth.go         # JWT, OAuth2, API Key handlers
│   │   │   ├── cache.go        # Response caching middleware
│   │   │   ├── cb.go           # Circuit breaker & retries
│   │   │   ├── limiter.go      # Rate limiting middleware
│   │   │   ├── logging.go      # Structured access logger
│   │   │   └── metrics.go      # Prometheus instrumentation
│   │   ├── models/             # Shared domain entities (Service, Route, User, etc.)
│   │   ├── pkg/                # Shared utilities
│   │   │   ├── cache/          # Redis and in-memory cache interfaces
│   │   │   ├── limiter/        # Distributed rate-limiter implementations
│   │   │   ├── proxy/          # HTTP & gRPC reverse proxy engines
│   │   │   └── rbac/           # Role-Based Access Control evaluator
│   │   ├── repository/         # PostgreSQL storage access layer (GORM/sqlx)
│   │   └── services/           # Shared business logic services (User management, Key rotation)
│   ├── pkg/                    # Public library code (importable by external projects)
│   │   └── sdk/                # Go SDK for interacting with the Admin API
│   ├── go.mod
│   └── go.sum
├── frontend/                   # React Admin Dashboard
│   ├── public/
│   ├── src/
│   │   ├── assets/             # Images, styles, global resources
│   │   ├── components/         # Reusable UI components (buttons, tables, cards, charts)
│   │   ├── context/            # Auth and global state providers
│   │   ├── hooks/              # React hooks (e.g., useMetrics, useConfig)
│   │   ├── layouts/            # Navigation and dashboard wrappers
│   │   ├── pages/              # Specific views (Dashboard, Services, Routes, Users, Audit Logs, Settings)
│   │   ├── services/           # API interaction client (using axios or fetch)
│   │   ├── utils/              # Helper functions (formatting, validation)
│   │   ├── App.tsx
│   │   ├── index.css
│   │   └── main.tsx
│   ├── package.json
│   ├── tsconfig.json
│   └── vite.config.ts
├── configs/                    # Default configurations
│   ├── gateway.default.yaml
│   └── admin.default.yaml
├── database/                   # Migrations and seed data
│   ├── migrations/             # SQL files for schema setup/updates
│   └── seeds/                  # Seed scripts for initial roles, users, and routing configs
├── deployments/                # Production and deployment configs
│   ├── docker/                 # Production Dockerfiles
│   ├── docker-compose.yaml     # Local multi-container development environment
│   └── kubernetes/             # Kubernetes manifests
│       ├── gateway-deployment.yaml
│       ├── admin-deployment.yaml
│       ├── ingress.yaml
│       └── configmaps.yaml
├── docs/                       # Architecture diagrams and specifications
└── scripts/                    # Utility scripts (e.g., token generation, benchmark runs)
```

---

## 3. Backend Architecture

The Go backend relies on clean architecture principles, separating transport protocols (HTTP/gRPC) from core domain logic and data persistence.

```
       +---------------------------------------------------+
       |                    Entrypoint                     |
       |             (cmd/gateway/ or cmd/admin/)          |
       +-------------------------+-------------------------+
                                 |
                                 v
       +---------------------------------------------------+
       |                 Middleware / HTTP                 |
       |            (internal/middleware/, router.go)      |
       +-------------------------+-------------------------+
                                 |
                                 v
       +---------------------------------------------------+
       |                  Service Layer                    |
       |                (internal/services/)               |
       +-------------------------+-------------------------+
                                 |
                                 v
       +-------------------------+-------------------------+
       |             Repository Layer / Redis              |
       |        (internal/repository/, internal/pkg/)      |
       +---------------------------------------------------+
```

### Module Responsibilities
*   **Gateway (internal/gateway)**: Orchestrates initialization, loads routing tables, listens for shutdown signals, and handles configuration updates.
*   **Router (internal/gateway/router.go)**: Performs fast path matching (trie-based or regex-based) matching request parameters against configured target upstream services.
*   **Reverse Proxy (internal/pkg/proxy)**: Wraps `httputil.ReverseProxy` to perform host header modification, path stripping, error mapping, and body buffering. Includes a custom gRPC proxy block.
*   **Authentication (internal/middleware/auth.go)**: Directs requests to correct auth validators based on route configuration (JWT, API Key, OAuth2 token introspection).
*   **Authorization & RBAC (internal/pkg/rbac)**: Evaluates consumer permissions (scopes, roles, resources) before allowing request forwarding.
*   **Rate Limiter (internal/pkg/limiter)**: Evaluates token buckets or sliding windows using Redis scripts.
*   **Load Balancer (internal/pkg/proxy)**: Tracks targets per upstream service and selects them based on chosen algorithms (Round Robin, Least Connections, Weighted Round Robin).
*   **Cache (internal/pkg/cache)**: Redis client implementation checking resource keys and caching HTTP responses matching strict idempotency headers.
*   **Circuit Breaker (internal/middleware/cb.go)**: Implements state machine (Closed, Open, Half-Open) per target.
*   **Health Checker (internal/gateway)**: Background worker running periodic active probes on all backend targets.
*   **Metrics & Logging**: Captures and exposes Prometheus counters/histograms and emits structured JSON logs.

---

## 4. Frontend Architecture

The admin console is built on React, TypeScript, TailwindCSS, and Vite. It utilizes a clean modular layout split by page context.

### Navigation and UI Layout
*   **Dashboard**: Main analytics overview. Showcases active traffic metrics, gateway health index, total requests, error rate curves, and cache hit ratios.
*   **Services & Routes**: Detailed forms to register upstream services, map target endpoints, set weight limits, configure circuit breakers, and customize path mappings.
*   **Access Management**: Admin views to register users, manage roles, configure client permissions, and issue API keys.
*   **Security & Rate Limits**: Interfaces to attach rate-limit thresholds (global, per-consumer, or per-route), caching rules, and authentication configurations.
*   **Logs & Audits**: Live logs view utilizing WebSockets to tail runtime gateway debug outputs, plus structured records for control plane configuration changes.

### Core Frontend Stack
*   **State Management**: Context API for global session state; React Query (`@tanstack/react-query`) to cache and sync server configuration status.
*   **Visualizations**: `recharts` for displaying real-time rates and response latencies.
*   **WebSocket Integration**: Establish a direct connection with the admin API `/api/v1/ws/logs` for real-time trace outputs.

---

## 5. Database Design

We use PostgreSQL for transactional, relational configuration management and audit logging.

```mermaid
erDiagram
    USERS {
        uuid id PK
        string email UK
        string password_hash
        boolean is_active
        timestamp created_at
    }
    ROLES {
        uuid id PK
        string name UK
        string description
    }
    PERMISSIONS {
        uuid id PK
        string action
        string resource
    }
    ROLE_PERMISSIONS {
        uuid role_id FK
        uuid permission_id FK
    }
    USER_ROLES {
        uuid user_id FK
        uuid role_id FK
    }
    CONSUMERS {
        uuid id PK
        string name
        string client_id UK
        string client_secret
        boolean is_active
        timestamp created_at
    }
    API_KEYS {
        uuid id PK
        uuid consumer_id FK
        string hashed_key UK
        string key_prefix
        timestamp expires_at
        boolean is_revoked
    }
    SERVICES {
        uuid id PK
        string name UK
        string host
        integer port
        string protocol
        boolean is_active
    }
    ROUTES {
        uuid id PK
        uuid service_id FK
        string name UK
        string paths
        string methods
        boolean strip_path
        boolean auth_required
        string auth_type
    }
    AUDIT_LOGS {
        uuid id PK
        uuid user_id FK
        string action
        string entity_type
        uuid entity_id
        string payload
        timestamp created_at
    }

    USERS ||--o{ USER_ROLES : has
    ROLES ||--o{ USER_ROLES : contains
    ROLES ||--o{ ROLE_PERMISSIONS : defines
    PERMISSIONS ||--o{ ROLE_PERMISSIONS : references
    CONSUMERS ||--o{ API_KEYS : issues
    SERVICES ||--o{ ROUTES : groups
    USERS ||--o{ AUDIT_LOGS : performs
```

### Table Details & Optimization
*   **API Keys**: Keys are stored hashed (`SHA-256`) to ensure database exposure does not compromise credentials. Only a plain prefix (e.g., `gw_key_live_...`) is kept for indexing and display.
*   **Indexing Strategy**:
    *   `routes(paths, methods)`: Composite index for fast matching.
    *   `api_keys(hashed_key)`: Unique index.
    *   `audit_logs(created_at)`: For sorting and range retention queries.
*   **Retention Policy**: Audit logs can grow exponentially. Implement partition tables based on monthly intervals (`PARTITION BY RANGE (created_at)`). Add cron scripts to purge or archive rows older than 90 days.

---

## 6. Redis Usage

Redis serves as the dynamic, shared-memory data store for the cluster.

| Use Case | Key Pattern | Data Structure | TTL Policy | Implementation Details |
| :--- | :--- | :--- | :--- | :--- |
| **Response Caching** | `gw:cache:<method>:<host>:<path>:<query_hash>` | String | Managed per route (e.g., 5 min) | Stores raw response payload, headers, and status code. |
| **Rate Limiting** | `gw:limiter:<entity_id>:<window_timestamp>` | Sorted Set (zset) or Hash | Dynamic expiry (sliding window) | Uses Redis transactions (pipeline) or Lua scripts for atomic updates. |
| **Session Storage** | `gw:session:<session_token>` | Hash | 30 minutes | Holds control plane dashboard admin sessions. |
| **Key Revocation List** | `gw:revocation:api_keys` | Set | No TTL | Keeps a fast blacklist lookup of rotated/invalidated keys. |
| **Target Failures** | `gw:cb:<target_host>` | String / Hash | Variable | Tracks consecutive failure counts for the circuit breaker. |
| **Config Broadcast** | `gw:events:config_updates` | Pub/Sub Channel | N/A | Triggers gateways to pull updated configurations. |

### Cache Invalidation Strategy
When updates occur (e.g., a service path changes, or a consumer is deleted), the Control Plane performs two actions:
1. Deletes the configuration cache keys directly.
2. Publishes a target-invalidation event via Redis Pub/Sub (`gw:events:config_updates`). All listening gateway nodes clear their internal memory-caches.

---

## 7. REST API Design (Admin API)

All endpoints require OAuth2/JWT authentication using standard Bearer tokens.

### Configuration APIs

#### Upstream Services
*   `GET /api/v1/services`
    *   Purpose: Retrieve a list of registered services.
    *   Response: `200 OK` with JSON array of services.
*   `POST /api/v1/services`
    *   Request: `{ "name": "user-service", "host": "users.internal.net", "port": 8080, "protocol": "http" }`
    *   Response: `201 Created` with details.
*   `DELETE /api/v1/services/:id`
    *   Response: `204 No Content`.

#### Routes
*   `GET /api/v1/routes`
*   `POST /api/v1/routes`
    *   Request: `{ "service_id": "<uuid>", "name": "get-users", "paths": ["/users"], "methods": ["GET"], "auth_type": "jwt" }`
    *   Response: `201 Created`.

#### Consumer Configuration
*   `GET /api/v1/consumers`
*   `POST /api/v1/consumers`
    *   Request: `{ "name": "partner-app" }`
*   `POST /api/v1/consumers/:id/keys`
    *   Purpose: Generate an API Key for a consumer.
    *   Response: `201 Created` with `{ "api_key": "gw_key_live_abcdef12345..." }` (Shown only once).

#### Rate Limiting Policies
*   `POST /api/v1/policies/rate-limit`
    *   Request: `{ "route_id": "<uuid>", "limit": 1000, "window_seconds": 60, "strategy": "sliding_window" }`

### Monitoring APIs
*   `GET /api/v1/metrics/realtime`
    *   Purpose: Active JSON summaries of latencies and request rates.
*   `GET /api/v1/logs/audit`
    *   Purpose: Paginated dashboard audit logs.
*   `GET /api/v1/ws/logs`
    *   Protocol: WebSocket.
    *   Purpose: Streams real-time filtered access logs to the admin UI.

---

## 8. Gateway Request Lifecycle

The sequential processing steps for an incoming request are detailed below:

```
Client Request
  │
  ├── 1. Gateway Engine Init (Read Request Context)
  │
  ├── 2. Router Match (Identify Upstream Route & Service)
  │      └── [No Match] ──> Return 404 Not Found
  │
  ├── 3. Authentication
  │      ├── Verify JWT / Validate API Key / Check OAuth2
  │      └── [Failed] ──> Return 401 Unauthorized
  │
  ├── 4. Authorization & RBAC
  │      ├── Validate Scopes, Roles, & Permissions
  │      └── [Failed] ──> Return 403 Forbidden
  │
  ├── 5. Rate Limiting
  │      ├── Run Redis Sliding Window Check
  │      └── [Exceeded] ──> Return 429 Too Many Requests
  │
  ├── 6. Cache Lookup
  │      ├── Check Redis for HTTP response matching request signature
  │      └── [Hit] ──> Send Cached Response directly to client (Fast Path)
  │
  ├── 7. Load Balancer & Health Check Evaluation
  │      ├── Fetch healthy target instance (Round Robin / Least Connections)
  │      └── [No Targets] ──> Return 503 Service Unavailable
  │
  ├── 8. Circuit Breaker Check
  │      ├── Verify state (Closed / Half-Open / Open)
  │      └── [Open] ──> Return 503 (or Trigger Fallback Response)
  │
  ├── 9. Reverse Proxy Forwarding (Data plane execution)
  │      ├── Write tracing headers (X-Request-ID)
  │      └── Dispatch client request to Backend Service
  │
  ├── 10. Cache Update & Capture Response
  │      └── If response is Cacheable, write content payload to Redis
  │
  ├── 11. Metrics & Logs Export
  │      ├── Increment Prometheus counters, record latency histogram
  │      └── Flush JSON structured access log details to stdout
  │
  v
Client Response Received
```

---

## 9. Authentication Architecture

The gateway supports multiple authentication methods configured on a per-route basis:

```mermaid
graph TD
    Request[Request Headers] -->|Check Auth Configuration| Router{Route Config}
    Router -->|JWT| JWTVerifier[Verify Signature, Expiry, Claims]
    Router -->|API Key| KeyVerifier[Lookup SHA-256 in Redis / DB]
    Router -->|OAuth2| OAuthVerifier[Perform Token Introspection]
    
    JWTVerifier -->|Success| InjectHeaders[Inject User Metadata Headers]
    KeyVerifier -->|Success| InjectHeaders
    OAuthVerifier -->|Success| InjectHeaders
```

### JWT Validation
*   **Local Signature Verification**: The Gateway loads public keys (JWKS endpoint or local configuration) and performs cryptographic validation (RS256, HS256) locally without making database calls.
*   **Context Generation**: Upon validation, the claims (`sub`, `iss`, `aud`, custom roles) are injected as request headers (e.g., `X-User-ID`, `X-User-Roles`) to upstream backend microservices.

### API Keys
*   **Secure Lookup Pattern**:
    1. Extract API key from the header `X-API-Key`.
    2. Check the global revocation blacklist cached in Redis.
    3. Calculate the `SHA-256` hash of the key.
    4. Validate the hashed string using a fast cache in Redis (`gw:apikey:<hash>`). If a cache miss occurs, query the PostgreSQL database.

### OAuth2 Integration
*   **Token Introspection**: For external OAuth providers, the gateway uses RFC 7662 token introspection. Active tokens and their metadata are cached locally in Redis using the token's TTL to minimize external HTTP overhead.

---

## 10. Authorization Architecture (RBAC)

Once authenticated, request scopes and roles are validated against the route policy.

### Data Model
*   **Role**: A collection of permissions (e.g., `admin`, `developer`, `billing`).
*   **Permission**: Defines an action on a resource (e.g., `write:services`, `read:users`).
*   **Policies**: Associations between consumers/users and roles.

### Enforcement Engine
The gateway constructs a runtime cache of roles and permissions. When a request hits a route:
1. The gateway extracts roles from the validated JWT claims or consumer context.
2. It fetches the required resource and action for the route (e.g., resource `users`, action `read` for route `/users`).
3. An access control evaluator (similar to Casbin or a lightweight Rego policy engine) checks:
   $$\text{HasPermission}(\text{Roles}, \text{Resource}, \text{Action})$$
4. If true, execution continues; otherwise, a `403 Forbidden` response is returned.

### Future ABAC Compatibility
To support Attribute-Based Access Control (ABAC), the authorization engine is designed to evaluate dynamic rules mapping client attributes (e.g., IP range, time of day) and request payload parameters to security outcomes.

---

## 11. Rate Limiting Architecture

| Strategy | Algorithm | Pros | Cons | Recommendation |
| :--- | :--- | :--- | :--- | :--- |
| **Fixed Window** | Reset counter at fixed intervals (e.g. hourly) | Extremely simple, low memory overhead. | Traffic spikes at boundaries can bypass limits (double limit allowed at boundary). | No (except for basic client plans). |
| **Leaky Bucket** | Constant processing rate; queues excess requests. | Smooths out bursty traffic, ensures stable load. | Introduces latency for requests waiting in queue. | No (not suitable for raw API responsiveness). |
| **Token Bucket** | Constant replenishment; permits bursts up to capacity. | Accommodates bursts; quick response. | Complex distributed locking sync. | Alternative. |
| **Sliding Window Log**| Log timestamps, count entries in interval. | Highly accurate, prevents boundary spikes. | High memory usage (stores every request timestamp). | No. |
| **Sliding Window Counter** | Estimate count based on current and previous window rate. | Highly accurate, low memory footprint. | Small mathematical approximation error (negligible). | **Yes (Recommended)** |

### Distributed Implementation Details (Redis)
We use a **Sliding Window Counter** using Redis Lua scripting to ensure atomic execution without race conditions:

```lua
-- KEYS[1] = Rate limit key (e.g., "rate:127.0.0.1")
-- ARGV[1] = Current window timestamp (Unix epoch in seconds)
-- ARGV[2] = Window size (e.g., 60)
-- ARGV[3] = Max limit

local now = tonumber(ARGV[1])
local window = tonumber(ARGV[2])
local limit = tonumber(ARGV[3])
local clear_before = now - window

-- Remove old logs outside window
redis.call('ZREMRANGEBYSCORE', KEYS[1], 0, clear_before)

-- Count requests in active window
local count = redis.call('ZCARD', KEYS[1])

if count < limit then
    -- Add unique member (using timestamp + random value to avoid collision)
    redis.call('ZADD', KEYS[1], now, now .. "_" .. math.random())
    -- Set TTL to match window
    redis.call('EXPIRE', KEYS[1], window)
    return {1, count + 1}
else
    return {0, count}
end
```

---

## 12. Load Balancer Design

Upstream services point to target groups, which contain one or more server endpoints (e.g., `10.0.1.5:8080`, `10.0.1.6:8080`).

### Supported Algorithms
1.  **Round Robin**: Tracks an atomic index offset per target pool and selects sequentially.
2.  **Least Connections**: Compares active connections monitored locally on the gateway node.
3.  **Weighted Round Robin**: Standard Round Robin adjusted for static target weights (e.g., a node with weight 2 receives twice as many requests as a node with weight 1).

### Health-Aware Routing & Failover
*   **Active Health Checks**: A background worker probes `/health` on all registered targets at scheduled intervals. If target check failures exceed a threshold (e.g., 3 consecutive failures), the target is marked as unhealthy.
*   **Passive Health Checks (Circuit Breaker)**: If a target returns 5xx errors for inline requests, the circuit breaker opens, temporarily disabling traffic redirection to that target.
*   **Retries**: If a targeted request fails due to a network connection issue, the gateway proxy automatically retries the request on the next available target in the pool (up to 3 times) before returning a `502 Bad Gateway` error.

---

## 13. Caching Architecture

Decouple cache configurations to balance latency benefits against data stale-risk.

```mermaid
graph LR
    Req[Incoming Request] --> Match{Cache Match?}
    Match -->|Yes| Hit[Check ETag / TTL] --> Return[Return Cached Value]
    Match -->|No| Miss[Proxy to Backend] --> Save[Write Response to Redis] --> Return
```

### Cache Key Structure
Cache keys are constructed deterministically from the request parameters:
$$\text{Key} = \text{"gw:cache:"} + \text{SHA256}(\text{Method} + \text{Host} + \text{Path} + \text{QueryParameters} + \text{Headers(SelectedKeys)}) $$

### Cache-Control Headers
*   **TTL**: Defined globally per route, but can be overridden by upstream response headers (e.g., `Cache-Control: max-age=60`).
*   **Bypass**: If the request contains `Cache-Control: no-cache` or `Pragma: no-cache`, the gateway bypasses the cache and forwards the request to the upstream target.
*   **Invalidation**: The Control Plane can purge caches based on patterns (e.g., invalidating prefix `gw:cache:*:users/*` when a user configuration is updated).

---

## 14. Concurrency Design

Go's concurrency model enables low-overhead execution for parallel connections.

### Worker Pools and Request Dispatching
*   **HTTP Server (net/http)**: Each connection is assigned its own goroutine automatically.
*   **Rate-Limiter & Logger Pools**: For long-running asynchronous tasks (such as writing database audit logs or sending metrics to external endpoints), we use buffered channels and a worker pool to prevent request blockages.

```
Request Goroutine ──> Channel (Buffered) ──> Worker Pool ──> Log Storage / Database
```

*   **Connection Pooling**: Configure the custom HTTP Transport client for the reverse proxy:
    *   `MaxIdleConns`: 10,000 (Prevents active connection teardown).
    *   `MaxIdleConnsPerHost`: 100 (Ensures keep-alive pools are ready).
    *   `IdleConnTimeout`: 90 seconds.

### Backpressure & Memory Safeguards
*   **Context Propagation**: Pass Go contexts across all handlers. If a client terminates a request early, timeouts propagate down to cancel Redis operations and close active upstream connections.
*   **Response Buffering Limits**: To prevent high-memory usage from massive file uploads or large responses, response bodies are streamed using small fixed-size chunks (e.g., 32KB buffers).

---

## 15. Configuration Management

Configuration is handled dynamically, with safe local overrides.

### Environment & Files
*   **Config Source**: On startup, config is read from `config.yaml` and overridden by environment variables (e.g., `GATEWAY_PORT=8080`, `DATABASE_URL=...`).
*   **Static vs. Dynamic Settings**: Database credentials and binding ports are static. Routing rules, policies, and API keys are dynamic.

### Hot Reload Configuration
We avoid restarting gateway nodes when configs update:
1. Control Plane writes new configs to PostgreSQL and publishes an event on Redis Pub/Sub: `{"action": "update_route", "route_id": "<uuid>"}`.
2. Gateway nodes subscribe to the config channel. On receipt, they fetch the specific database record.
3. The internal routing map is updated atomically using a read-write lock (`sync.RWMutex`) or a atomic pointer swap (`atomic.Value`).

---

## 16. Logging

We use standard structured logging formats optimized for ingestion.

### Log Categories
1.  **Access Logs**: Written in JSON format to stdout, capturing:
    *   `timestamp`, `request_id`, `client_ip`, `method`, `path`, `status_code`, `latency_ms`, `upstream_target`, `user_agent`.
2.  **Audit Logs**: Written directly to the PostgreSQL database by the control plane, documenting configuration changes.
3.  **Security Logs**: Records of critical security events (e.g., brute force warnings, invalid signatures, missing rate limit keys).

### Request Tracing
The gateway checks for incoming `X-Request-ID` or `traceparent` headers (W3C Trace Context). If missing, it generates a unique UUIDv4 and propagates it throughout the request execution chain, injecting it into upstream headers.

---

## 17. Metrics & Observability

Gateway nodes export Prometheus metrics via `/metrics` (default port `9090`).

### Exported Metrics

| Metric Name | Type | Description / Labels |
| :--- | :--- | :--- |
| `gateway_requests_total` | Counter | Total request count. Labels: `route`, `method`, `status` |
| `gateway_request_duration_seconds` | Histogram | Request latency distributions. Labels: `route`, `service` |
| `gateway_cache_hits_total` | Counter | Total cache lookups. Labels: `route`, `result` (hit/miss) |
| `gateway_active_connections` | Gauge | Active connections. Labels: `service` |
| `gateway_rate_limit_exceeded_total` | Counter | Count of rejected requests. Labels: `route`, `client_ip` |
| `gateway_backend_health_status` | Gauge | Active backend state. Labels: `service`, `target` (1=healthy, 0=unhealthy) |

### Grafana Integration
Prometheus scrapes the gateway instances. A pre-built Grafana dashboard displays:
*   P95 and P99 latency curves.
*   Request rate metrics.
*   Percentage of HTTP 4xx/5xx status responses.
*   Cache efficiency charts.

---

## 18. Security Hardening

The gateway includes several layers of defense to protect backend resources.

### Architectural Safeguards
*   **TLS Termination**: Enforce TLS 1.3 with secure cipher suites. Terminate SSL at the gateway node to offload decryption work from backend microservices.
*   **Security Headers**: Inject default secure headers:
    *   `Strict-Transport-Security: max-age=63072000; includeSubDomains; preload`
    *   `X-Frame-Options: DENY`
    *   `X-Content-Type-Options: nosniff`
    *   `Content-Security-Policy: default-src 'self'`
*   **CORS Management**: Enforce route-specific CORS policies matching valid origin domains, allowed headers, and HTTP methods.

### Traffic Safeguards
*   **Input Validation**: Reject requests with URI lengths > 2048 bytes or headers exceeding 8KB.
*   **Secrets Storage**: Database credentials, secret keys, and certificates are injected as environment variables (or mounted using Kubernetes Secrets) rather than hardcoded in source files.

---

## 19. Deployment Design

```
                     Internet
                        │ (HTTPS)
                        v
              ┌──────────────────┐
              │ L4 Load Balancer │
              └────────┬─────────┘
                       │
         ┌─────────────┴─────────────┐
         ▼                           ▼
┌──────────────────┐       ┌──────────────────┐
│   Gateway Node   │       │   Gateway Node   │
│   (Data Plane)   │       │   (Data Plane)   │
└────────┬─────────┘       └────────┬─────────┘
         │                          │
         ├──────────────────────────┼───────────────┐
         ▼                          ▼               ▼
┌──────────────────┐       ┌──────────────────┐ ┌───────────────┐
│  Backend Service │       │  Backend Service │ │ Redis Cluster │
│     (Target)     │       │     (Target)     │ └───────────────┘
└──────────────────┘       └──────────────────┘
```

### Docker Compose Local Setup
*   **`docker-compose.yaml`**: Spins up two instances of `gateway-node`, one instance of `admin-api`, PostgreSQL, Redis, and Prometheus.
*   **Networking**: A private bridge network isolates backend database traffic while exposing port `8000` (Gateway Data Plane) and `8080` (Control Plane API) locally.

### Kubernetes Production Setup
*   **Horizontal Pod Autoscaler (HPA)**: Scales the gateway pods based on target CPU utilization (e.g., > 70%) or custom Prometheus traffic throughput.
*   **Rolling Updates**: Standard `RollingUpdate` deployment strategies are used:
    *   `maxSurge: 25%`
    *   `maxUnavailable: 0`
*   **Health Probes**:
    *   `livenessProbe`: Checks `/healthz` on the gateway port.
    *   `readinessProbe`: Checks database connectivity and internal route setup before receiving traffic.

---

## 20. Future Plugin Architecture

The gateway is built with extensibility in mind, allowing future plugins to modify request/response lifecycles.

### Plugin Interface
```go
package plugin

import "net/http"

type Plugin interface {
    Name() string
    Configure(configJSON string) error
    OnRequest(w http.ResponseWriter, r *http.Request) (proceed bool, err error)
    OnResponse(r *http.Request, resp *http.Response) error
}
```

### Registration Lifecycle
1.  **Discovery**: On startup, dynamic binaries (.so files built via Go plugins) are loaded from `/usr/local/gateway/plugins/`. Alternatively, WebAssembly (Wasm) modules are loaded for safer isolation (using libraries like `wazero`).
2.  **Mounting**: The routing engine maps configuration plugins to their target routes (e.g., attaching a `header-transformation` plugin to the `/legacy-api` route).
3.  **Execution Execution**: The gateway runs matching plugins in sequence during the middleware phase.

---

## 21. Development Roadmap

We partition implementation into 12 milestones:

*   **Milestone 1: Foundations & Reverse Proxy**
    *   Setup Go project structure, configure basic HTTP router, and implement a single-backend reverse proxy using `httputil.ReverseProxy`.
*   **Milestone 2: Dynamic Routing Engine**
    *   Implement trie-based path matching supporting dynamic path params, host routing, method filtering, and configuration updates.
*   **Milestone 3: Database & Control Plane APIs**
    *   Set up PostgreSQL schemas and build the initial REST Admin API for registering services and routes.
*   **Milestone 4: JWT & API Key Authentication**
    *   Develop authentication middleware validating JWT signatures (JWKS) and database-backed API keys.
*   **Milestone 5: Distributed Redis Rate Limiting**
    *   Integrate Redis client and implement the sliding window counter algorithm using Lua scripting.
*   **Milestone 6: RBAC Authorization**
    *   Implement user roles, scopes, and target resource evaluations in middleware.
*   **Milestone 7: Response Caching**
    *   Implement Redis response caching with cache key generation, TTL processing, and dynamic cache bypass.
*   **Milestone 8: Load Balancing & Health Checks**
    *   Support multiple targets per service with Round Robin and Weighted selection. Implement background health checks.
*   **Milestone 9: Circuit Breaker & Resilience**
    *   Implement state transitions (Closed, Open, Half-Open) per target target. Support retries and timeout settings.
*   **Milestone 10: Observability (Prometheus & Logging)**
    *   Setup Prometheus metrics export and format access/audit logs to structured JSON.
*   **Milestone 11: Admin Dashboard UI**
    *   Develop the React dashboard interface to view traffic stats, query audit records, and manage routes.
*   **Milestone 12: Containerization & Deployment**
    *   Package with Docker Compose and write Kubernetes deployment configuration manifests.

---

## 22. Coding Standards

### Go Standards
*   **Dependency Injection**: Initialize database handles, cache clients, and logger utilities in `main.go` and inject them explicitly into constructors (e.g., `NewGatewayMiddleware(db, redisClient, logger)`). Avoid global mutable singletons.
*   **Interfaces**: Keep interfaces small and consumer-owned. Define interfaces where they are consumed rather than where they are implemented.
*   **Error Handling**: Use wrapped errors (`fmt.Errorf("context: %w", err)`) to preserve execution context. Avoid dropping errors.
*   **Testing**: Maintain > 80% coverage for core middlewares and routing logics using Go's `testing` library and `httptest`.

### React Standards
*   **TypeScript Types**: Define interfaces for all API payloads and components. Avoid `any`.
*   **Component Structure**: Functional components using hooks. Keep state local where possible.

---

## 23. Potential Challenges & Mitigations

*   **High Concurrency Overhead**: High traffic can saturate system memory.
    *   *Mitigation*: Leverage connection pooling on the reverse proxy client and stream responses using small, fixed-size buffers instead of reading entire payloads into memory.
*   **Distributed Rate Limit Contention**: Frequent Redis Lua script execution can cause latency spikes under high loads.
    *   *Mitigation*: Implement local token buckets that sync periodically with Redis, reducing the frequency of remote calls per request.
*   **Cache Stampede**: When a hot cache key expires, multiple concurrent requests will attempt to fetch from the backend at once.
    *   *Mitigation*: Implement single-flight request grouping (`golang.org/x/sync/singleflight`) to ensure only one call is made to the upstream service, sharing the result with duplicate requests.
*   **Database Scaling Bottlenecks**: High traffic reading route settings can exhaust PostgreSQL connections.
    *   *Mitigation*: Store all route configurations in local gateway memory. Only refresh memory tables when notified via Redis Pub/Sub.

