package main

import (
	"context"
	"log"
	"time"

	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/database"
	"github.com/mehul/distributed-api-gateway/internal/gateway"
	"github.com/mehul/distributed-api-gateway/internal/repository"
)

func main() {
	log.Println("Initializing Distributed Secure API Gateway...")

	// 1. Load configuration
	cfg := config.Load()

	// 2. Connect to database
	_, db, err := database.Connect(cfg.DatabaseDSN)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	// 3. Migrate tables
	if err := database.Migrate(db); err != nil {
		log.Fatalf("Database migration failed: %v", err)
	}

	// 4. Initialize repository
	repo := repository.NewRepository(db)

	// 5. Instantiate Gateway Engine
	engine, err := gateway.NewEngine(cfg, repo)
	if err != nil {
		log.Fatalf("Failed to initialize gateway engine: %v", err)
	}

	// 6. Start routing tables sync loop
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.StartSyncLoop(ctx, 5*time.Second)

	// 7. Start Gateway HTTP Server
	if err := engine.Start(); err != nil {
		log.Fatalf("Gateway server terminated: %v", err)
	}
}
