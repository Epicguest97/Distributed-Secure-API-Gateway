package balancer

import (
	"fmt"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Target represents a single backend server instance.
type Target struct {
	URL    string
	Weight int // for weighted round-robin; default 1

	mu              sync.RWMutex
	healthy         bool
	activeConns     int64
	consecutiveFail int
}

func (t *Target) IsHealthy() bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.healthy
}

func (t *Target) SetHealthy(healthy bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.healthy = healthy
}

func (t *Target) IncrConns() { atomic.AddInt64(&t.activeConns, 1) }
func (t *Target) DecrConns() { atomic.AddInt64(&t.activeConns, -1) }
func (t *Target) ActiveConns() int64 { return atomic.LoadInt64(&t.activeConns) }

// Pool manages a set of backend targets with a chosen load-balancing algorithm.
type Pool struct {
	mu      sync.RWMutex
	targets []*Target
	rrIdx   uint64 // atomic round-robin counter
}

// NewPool creates a new target pool.
func NewPool(urls []string) *Pool {
	p := &Pool{}
	for _, u := range urls {
		p.targets = append(p.targets, &Target{URL: u, Weight: 1, healthy: true})
	}
	return p
}

// AddTarget registers a new backend target.
func (p *Pool) AddTarget(url string, weight int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if weight <= 0 {
		weight = 1
	}
	p.targets = append(p.targets, &Target{URL: url, Weight: weight, healthy: true})
}

// Targets returns all targets.
func (p *Pool) Targets() []*Target {
	p.mu.RLock()
	defer p.mu.RUnlock()
	cp := make([]*Target, len(p.targets))
	copy(cp, p.targets)
	return cp
}

// HealthyTargets returns only healthy targets.
func (p *Pool) HealthyTargets() []*Target {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []*Target
	for _, t := range p.targets {
		if t.IsHealthy() {
			out = append(out, t)
		}
	}
	return out
}

// Algorithm defines the load-balancing strategy.
type Algorithm string

const (
	RoundRobin         Algorithm = "round_robin"
	LeastConnections   Algorithm = "least_connections"
	WeightedRoundRobin Algorithm = "weighted_round_robin"
)

// Next selects the next backend target based on the algorithm.
func (p *Pool) Next(algo Algorithm) *Target {
	healthy := p.HealthyTargets()
	if len(healthy) == 0 {
		return nil
	}

	switch algo {
	case LeastConnections:
		best := healthy[0]
		for _, t := range healthy[1:] {
			if t.ActiveConns() < best.ActiveConns() {
				best = t
			}
		}
		return best

	case WeightedRoundRobin:
		// Expand targets into weighted virtual list
		var weighted []*Target
		for _, t := range healthy {
			for i := 0; i < t.Weight; i++ {
				weighted = append(weighted, t)
			}
		}
		if len(weighted) == 0 {
			return nil
		}
		idx := atomic.AddUint64(&p.rrIdx, 1)
		return weighted[int(idx-1)%len(weighted)]

	default: // RoundRobin
		idx := atomic.AddUint64(&p.rrIdx, 1)
		return healthy[int(idx-1)%len(healthy)]
	}
}

// HealthChecker runs periodic active probes against all registered targets.
type HealthChecker struct {
	pool      *Pool
	path      string        // health check path e.g. "/health"
	interval  time.Duration
	timeout   time.Duration
	threshold int           // consecutive failures before marking unhealthy
	stopCh    chan struct{}
}

// NewHealthChecker creates a new HealthChecker for a pool.
func NewHealthChecker(pool *Pool, path string, interval, timeout time.Duration, threshold int) *HealthChecker {
	return &HealthChecker{
		pool:      pool,
		path:      path,
		interval:  interval,
		timeout:   timeout,
		threshold: threshold,
		stopCh:    make(chan struct{}),
	}
}

// Start launches the health check loop in the background.
func (hc *HealthChecker) Start() {
	go func() {
		ticker := time.NewTicker(hc.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				hc.checkAll()
			case <-hc.stopCh:
				return
			}
		}
	}()
}

// Stop halts the health check loop.
func (hc *HealthChecker) Stop() { close(hc.stopCh) }

func (hc *HealthChecker) checkAll() {
	for _, t := range hc.pool.Targets() {
		go hc.check(t)
	}
}

func (hc *HealthChecker) check(t *Target) {
	client := &http.Client{Timeout: hc.timeout}
	url := fmt.Sprintf("%s%s", t.URL, hc.path)
	resp, err := client.Get(url)
	if err != nil || resp.StatusCode >= 500 {
		t.mu.Lock()
		t.consecutiveFail++
		if t.consecutiveFail >= hc.threshold {
			if t.healthy {
				log.Printf("Health check FAIL → marking %s UNHEALTHY (failures: %d)", t.URL, t.consecutiveFail)
			}
			t.healthy = false
		}
		t.mu.Unlock()
		return
	}
	_ = resp.Body.Close()

	t.mu.Lock()
	if !t.healthy {
		log.Printf("Health check PASS → marking %s HEALTHY", t.URL)
	}
	t.healthy = true
	t.consecutiveFail = 0
	t.mu.Unlock()
}
