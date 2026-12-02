package database

import (
	"argus_be/src/config"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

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
		return SanitizeError(err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return SanitizeError(err)
	}

	// Verify that Supabase is reachable.
	if err := sqlDB.Ping(); err != nil {
		sqlDB.Close()
		return SanitizeError(err)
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

// urlPattern matches PostgreSQL connection URLs.
var urlPattern = regexp.MustCompile(`postgres(ql)?://\S+`)

// SanitizeError returns a connection error without the details of
// config.DatabaseURL (URL, password, user, host), which drivers may include
// in their messages, so it can be logged or printed safely.
func SanitizeError(err error) error {
	if err == nil {
		return nil
	}
	message := urlPattern.ReplaceAllString(err.Error(), "<redacted-url>")
	if u, parseErr := url.Parse(config.DatabaseURL); parseErr == nil {
		password, _ := u.User.Password()
		for _, secret := range []string{config.DatabaseURL, password, u.User.Username(), u.Hostname()} {
			if len(secret) >= 4 {
				message = strings.ReplaceAll(message, secret, "<redacted>")
			}
		}
	}
	return errors.New("database: " + message)
}
