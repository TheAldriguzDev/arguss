package config

import (
	"errors"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

var (
	DatabaseURL    string
	JWTSecret      string
	Port           string
	AppEnv         string
	CORSOrigins    string
	CookieSecure   bool
	CookieSameSite string
	// Return the detection details in redeem responses (honeypage demo only).
	ExposeDetection bool
)

func LoadConfig() error {
	// Load variables from .env.
	// If the file doesn't exist, use the environment variables
	// already provided by the operating system.
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	// Database and authentication configuration.
	DatabaseURL = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	JWTSecret = os.Getenv("JWT_SECRET")

	if DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}

	if len(JWTSecret) < 32 {
		return errors.New("JWT_SECRET must be at least 32 bytes")
	}

	// HTTP server configuration.
	Port = os.Getenv("PORT")
	if Port == "" {
		Port = "8080"
	}

	// Application environment.
	AppEnv = os.Getenv("APP_ENV")
	if AppEnv == "" {
		AppEnv = "development"
	}
	if AppEnv != "development" && AppEnv != "production" {
		return errors.New("invalid APP_ENV")
	}

	// Frontend origins allowed to call our backend.
	CORSOrigins = os.Getenv("CORS_ORIGINS")
	if CORSOrigins == "" && AppEnv == "development" {
		CORSOrigins = "http://localhost:3000,http://localhost:5173"
	}
	if CORSOrigins == "" {
		return errors.New("CORS_ORIGINS is required in production")
	}

	// Authentication cookie configuration.
	CookieSecure = AppEnv == "production"
	CookieSameSite = "lax"

	// Detection details help attackers evade detection: never in production.
	ExposeDetection = AppEnv == "development"

	return nil
}
