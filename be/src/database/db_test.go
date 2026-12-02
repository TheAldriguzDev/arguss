package database

import (
	"errors"
	"strings"
	"testing"

	"argus_be/src/config"
)

// Connection errors never reveal the URL, password, user or host.
func TestSanitizeError(t *testing.T) {
	previous := config.DatabaseURL
	config.DatabaseURL = "postgresql://synthetic.user:Synthetic-Secret-42@db.example.invalid:6543/postgres?sslmode=require"
	t.Cleanup(func() { config.DatabaseURL = previous })

	raw := errors.New(`failed to connect to user=synthetic.user database=postgres: db.example.invalid:6543: ` +
		`password authentication failed (Synthetic-Secret-42); dsn ` + config.DatabaseURL)
	got := SanitizeError(raw).Error()
	for _, secret := range []string{"Synthetic-Secret-42", "synthetic.user", "db.example.invalid", "postgresql://"} {
		if strings.Contains(got, secret) {
			t.Fatalf("%q leaks %q", got, secret)
		}
	}
	if !strings.Contains(got, "password authentication failed") || SanitizeError(nil) != nil {
		t.Fatalf("unexpected sanitized error %q", got)
	}
}
