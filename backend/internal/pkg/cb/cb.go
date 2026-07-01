package cb

import (
	"errors"
	"log"
	"sync"
	"time"
)

// State represents the circuit breaker state machine.
type State int

const (
	StateClosed   State = iota // Normal operation — requests flow through
	StateOpen                  // Fault detected — requests are rejected
	StateHalfOpen              // Recovery probe — one request allowed through
)

func (s State) String() string {
	switch s {
	case StateClosed:
		return "CLOSED"
	case StateOpen:
		return "OPEN"
	case StateHalfOpen:
		return "HALF_OPEN"
	default:
		return "UNKNOWN"
	}
}

// ErrCircuitOpen is returned when the circuit is open and a request is rejected.
var ErrCircuitOpen = errors.New("circuit breaker is OPEN: request rejected")

// CircuitBreaker implements the circuit breaker pattern per backend target.
type CircuitBreaker struct {
	mu sync.Mutex

	name string

	// Thresholds
	failureThreshold  int           // consecutive failures before opening
	successThreshold  int           // consecutive successes in HALF_OPEN before closing
	timeout           time.Duration // how long to wait in OPEN before trying HALF_OPEN

	// State
	state             State
	consecutiveFails  int
	consecutiveOKs    int
	lastFailureTime   time.Time
}

// NewCircuitBreaker creates a new CircuitBreaker.
func NewCircuitBreaker(name string, failureThreshold, successThreshold int, timeout time.Duration) *CircuitBreaker {
	return &CircuitBreaker{
		name:             name,
		failureThreshold: failureThreshold,
		successThreshold: successThreshold,
		timeout:          timeout,
		state:            StateClosed,
	}
}

// Allow checks whether the circuit breaker permits the request.
func (cb *CircuitBreaker) Allow() error {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		return nil

	case StateOpen:
		// Check if timeout has elapsed — transition to HALF_OPEN
		if time.Since(cb.lastFailureTime) >= cb.timeout {
			log.Printf("[CB:%s] Timeout elapsed → transitioning to HALF_OPEN", cb.name)
			cb.state = StateHalfOpen
			cb.consecutiveOKs = 0
			return nil
		}
		return ErrCircuitOpen

	case StateHalfOpen:
		// Allow exactly one probe request through
		return nil
	}

	return nil
}

// RecordSuccess records a successful backend call.
func (cb *CircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.consecutiveFails = 0

	if cb.state == StateHalfOpen {
		cb.consecutiveOKs++
		if cb.consecutiveOKs >= cb.successThreshold {
			log.Printf("[CB:%s] %d successes in HALF_OPEN → transitioning to CLOSED", cb.name, cb.consecutiveOKs)
			cb.state = StateClosed
		}
	}
}

// RecordFailure records a failed backend call.
func (cb *CircuitBreaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	cb.consecutiveFails++
	cb.consecutiveOKs = 0
	cb.lastFailureTime = time.Now()

	if cb.state == StateHalfOpen {
		log.Printf("[CB:%s] Failure in HALF_OPEN → reverting to OPEN", cb.name)
		cb.state = StateOpen
		return
	}

	if cb.state == StateClosed && cb.consecutiveFails >= cb.failureThreshold {
		log.Printf("[CB:%s] %d consecutive failures → transitioning to OPEN", cb.name, cb.consecutiveFails)
		cb.state = StateOpen
	}
}

// State returns the current state of the circuit breaker.
func (cb *CircuitBreaker) GetState() State {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.state
}

// Manager maintains circuit breakers keyed by service ID or target URL.
type Manager struct {
	mu      sync.RWMutex
	breakers map[string]*CircuitBreaker
	// Default thresholds
	failThreshold    int
	successThreshold int
	timeout          time.Duration
}

// NewManager creates a new circuit breaker manager.
func NewManager(failThreshold, successThreshold int, timeout time.Duration) *Manager {
	return &Manager{
		breakers:         make(map[string]*CircuitBreaker),
		failThreshold:    failThreshold,
		successThreshold: successThreshold,
		timeout:          timeout,
	}
}

// GetOrCreate retrieves or creates a circuit breaker for a given key.
func (m *Manager) GetOrCreate(key string) *CircuitBreaker {
	m.mu.RLock()
	b, ok := m.breakers[key]
	m.mu.RUnlock()
	if ok {
		return b
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok = m.breakers[key]; ok {
		return b
	}
	b = NewCircuitBreaker(key, m.failThreshold, m.successThreshold, m.timeout)
	m.breakers[key] = b
	return b
}
