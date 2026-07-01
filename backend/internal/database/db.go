package database

import (
	"log"
	"strings"

	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/mehul/distributed-api-gateway/internal/models"
)

// Connect initializes the GORM database connection based on the DSN.
func Connect(dsn string) (*gorm.Config, *gorm.DB, error) {
	var dialector gorm.Dialector

	if strings.Contains(dsn, "host=") || strings.HasPrefix(dsn, "postgres://") {
		log.Println("Connecting to PostgreSQL database...")
		dialector = postgres.Open(dsn)
	} else {
		log.Printf("Connecting to SQLite database (DSN: %s)...", dsn)
		if dsn == "" {
			dsn = "file::memory:?cache=shared"
		}
		dialector = sqlite.Open(dsn)
	}

	gormCfg := &gorm.Config{}
	db, err := gorm.Open(dialector, gormCfg)
	if err != nil {
		return nil, nil, err
	}

	return gormCfg, db, nil
}

// Migrate performs database schema auto-migrations.
func Migrate(db *gorm.DB) error {
	log.Println("Running database migrations...")
	return db.AutoMigrate(
		&models.Service{},
		&models.Route{},
		&models.Consumer{},
		&models.APIKey{},
	)
}
