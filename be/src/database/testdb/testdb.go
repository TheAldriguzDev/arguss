// Package testdb provides helpers for tests that need the real database.
// Every test runs inside a transaction that is rolled back when it ends,
// so nothing is persisted.
package testdb

import (
	"argus_be/src/config"
	"argus_be/src/database"
	"argus_be/src/database/models"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"gorm.io/gorm"
)

var (
	connectOnce sync.Once
	connectErr  error
	databaseURL string
)

// Connect opens the connection configured in be/.env once per test binary and
// returns it. Writes made through it are committed: tests using it directly
// must delete their own records. The test is skipped without a database.
func Connect(t *testing.T) *gorm.DB {
	t.Helper()

	connectOnce.Do(func() {
		_, file, _, _ := runtime.Caller(0)
		env, err := godotenv.Read(filepath.Join(filepath.Dir(file), "../../../.env"))
		if err != nil {
			return
		}

		databaseURL = env["DATABASE_URL"]
		if databaseURL == "" {
			return
		}

		config.DatabaseURL = databaseURL
		connectErr = database.Connect()
	})

	if databaseURL == "" {
		t.Skip("DATABASE_URL not configured in be/.env")
	}
	if connectErr != nil {
		// database.Connect already sanitizes its errors (no URL or credentials).
		t.Fatalf("connect to database: %v", connectErr)
	}

	return database.DB
}

// Begin returns a transaction that is rolled back when the test ends.
func Begin(t *testing.T) *gorm.DB {
	t.Helper()

	tx := Connect(t).Begin()
	if tx.Error != nil {
		t.Fatalf("begin transaction: %v", tx.Error)
	}
	t.Cleanup(func() { tx.Rollback() })

	return tx
}

// Account creates an account with a unique email.
func Account(t *testing.T, tx *gorm.DB) models.Account {
	t.Helper()

	account := models.Account{
		FirstName:    "Test",
		LastName:     "Account",
		Email:        uuid.NewString() + "@argus.test",
		PasswordHash: "not-a-real-hash",
	}
	create(t, tx, &account)

	return account
}

// Observation creates an observation with the given identifiers.
func Observation(t *testing.T, tx *gorm.DB, accountID uuid.UUID, eventType string, deviceID, localID *uuid.UUID) models.Observation {
	t.Helper()

	observation := models.Observation{
		AccountID:      accountID,
		EventType:      eventType,
		DeviceCookieID: deviceID,
		LocalStorageID: localID,
	}
	create(t, tx, &observation)

	return observation
}

// Promotion creates a promotion with a unique code.
func Promotion(t *testing.T, tx *gorm.DB, active bool) models.Promotion {
	t.Helper()

	promotion := models.Promotion{
		Code:   "TEST-" + uuid.NewString(),
		Active: &active,
	}
	create(t, tx, &promotion)

	return promotion
}

// create inserts a record and fails the test on error.
func create(t *testing.T, tx *gorm.DB, value any) {
	t.Helper()

	if err := tx.Create(value).Error; err != nil {
		t.Fatalf("create %T: %v", value, err)
	}
}
