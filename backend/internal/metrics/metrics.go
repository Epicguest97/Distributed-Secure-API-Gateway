package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	// RequestsTotal counts all gateway requests by method, route name, and HTTP status code.
	RequestsTotal = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gateway_requests_total",
			Help: "Total number of HTTP requests processed by the gateway.",
		},
		[]string{"method", "route", "status"},
	)

	// RequestDuration records the latency distribution of gateway requests.
	RequestDuration = promauto.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "gateway_request_duration_seconds",
			Help:    "Histogram of request durations (seconds).",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "route"},
	)

	// CacheHits counts cache lookup outcomes.
	CacheHits = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gateway_cache_hits_total",
			Help: "Total cache lookup outcomes.",
		},
		[]string{"route", "result"}, // result: "hit" | "miss"
	)

	// RateLimitExceeded counts rate-limited requests.
	RateLimitExceeded = promauto.NewCounterVec(
		prometheus.CounterOpts{
			Name: "gateway_rate_limit_exceeded_total",
			Help: "Total requests rejected by the rate limiter.",
		},
		[]string{"route"},
	)

	// ActiveConnections tracks current in-flight connections.
	ActiveConnections = promauto.NewGauge(
		prometheus.GaugeOpts{
			Name: "gateway_active_connections",
			Help: "Number of currently active gateway connections.",
		},
	)

	// BackendHealthStatus reports each backend target's health (1=healthy, 0=unhealthy).
	BackendHealthStatus = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "gateway_backend_health_status",
			Help: "Health status of backend targets (1=healthy, 0=unhealthy).",
		},
		[]string{"service", "target"},
	)

	// CircuitBreakerState reports the circuit breaker state (0=closed, 1=open, 2=half-open).
	CircuitBreakerState = promauto.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "gateway_circuit_breaker_state",
			Help: "Circuit breaker state per target (0=closed, 1=open, 2=half-open).",
		},
		[]string{"target"},
	)
)
