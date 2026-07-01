package gateway

import (
	"context"
	"log"
	"time"

	"github.com/mehul/distributed-api-gateway/internal/models"
)

// SyncRoutes queries the database repository to reload and rebuild the router mappings.
func (e *Engine) SyncRoutes() error {
	if e.repo == nil {
		return nil // No database repository configured, skip sync
	}

	// Fetch active services
	services, err := e.repo.GetActiveServices()
	if err != nil {
		return err
	}

	// Fetch active routes
	routes, err := e.repo.GetActiveRoutes()
	if err != nil {
		return err
	}

	// Convert services slice to a lookup map
	serviceMap := make(map[string]*models.Service)
	for _, s := range services {
		serviceMap[s.ID] = s
	}

	// Update router mappings atomically
	e.router.UpdateRoutes(routes, serviceMap)
	log.Printf("Gateway routing tables synchronized: %d active routes, %d active services loaded", len(routes), len(services))
	return nil
}

// StartSyncLoop runs a background goroutine that polls the database for changes.
func (e *Engine) StartSyncLoop(ctx context.Context, interval time.Duration) {
	if e.repo == nil {
		log.Println("Database repository not configured, gateway sync loop disabled")
		return
	}

	log.Printf("Starting routing sync loop with interval %v", interval)

	// Perform initial sync
	if err := e.SyncRoutes(); err != nil {
		log.Printf("Initial routing sync failed: %v", err)
	}

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				if err := e.SyncRoutes(); err != nil {
					log.Printf("Background routing sync failed: %v", err)
				}
			case <-ctx.Done():
				log.Println("Gateway sync loop stopped")
				return
			}
		}
	}()
}
