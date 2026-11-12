package database

import (
	"argus_be/src/config"
	"context"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// DB is the shared PostgreSQL connection pool.
var DB *gorm.DB

// Connect initializes the database connection.
func Connect() error {
	db, err := gorm.Open(
		postgres.Open(config.DatabaseURL),
		&gorm.Config{
			TranslateError: true,
		},
	)
	if err != nil {
		return err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}

	// Verify that Supabase is reachable.
	if err := sqlDB.Ping(); err != nil {
		sqlDB.Close()
		return err
	}

	sqlDB.SetMaxOpenConns(5)
	DB = db

	return nil
}

// Ping checks whether the database is reachable.
func Ping(ctx context.Context) error {
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}

	return sqlDB.PingContext(ctx)
}

// Close closes the database connection pool.
func Close() error {
	if DB == nil {
		return nil
	}

	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}

	return sqlDB.Close()
}
