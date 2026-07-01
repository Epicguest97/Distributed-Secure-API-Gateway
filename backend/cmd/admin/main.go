package main

import (
	"log"
	"net/http"
	"strconv"

	"github.com/mehul/distributed-api-gateway/internal/admin"
	"github.com/mehul/distributed-api-gateway/internal/config"
	"github.com/mehul/distributed-api-gateway/internal/database"
	"github.com/mehul/distributed-api-gateway/internal/repository"
)

func main() {
	log.Println("Initializing Admin Control Plane...")

	// 1. Load config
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

	// 5. Initialize admin server
	srv := admin.NewServer(cfg, repo)

	// Admin API listens on PORT 8080 by default (or configs)
	adminPort := 8080
	addr := ":" + strconv.Itoa(adminPort)
	log.Printf("Admin Control Plane starting on %s", addr)
	
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatalf("Admin server terminated: %v", err)
	}
}
