package config

import (
	"errors"
	"net/netip"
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
	// Reverse proxies allowed to report the client address in
	// X-Forwarded-For. Empty: the socket peer is the client.
	TrustedProxies []netip.Prefix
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

	// Reverse proxies in front of the backend (none by default).
	proxies, err := parseTrustedProxies(os.Getenv("TRUSTED_PROXIES"))
	if err != nil {
		return err
	}
	TrustedProxies = proxies

	return nil
}

// parseTrustedProxies parses a comma-separated list of IP addresses and CIDR
// ranges ("10.0.0.0/8, 192.0.2.7"). A single address becomes a one-address range.
func parseTrustedProxies(value string) ([]netip.Prefix, error) {
	proxies := []netip.Prefix{}
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(entry); err == nil {
			proxies = append(proxies, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(entry)
		if err != nil {
			return nil, errors.New("invalid TRUSTED_PROXIES entry: " + entry)
		}
		addr = addr.Unmap()
		proxies = append(proxies, netip.PrefixFrom(addr, addr.BitLen()))
	}
	return proxies, nil
}
