// Command backfill-email-features computes the email features of every
// existing account and upserts them into account_email_features, with the
// same functions used at signup. It is idempotent: running it again rewrites
// the same values. It never deletes or modifies accounts.
//
// Usage (from be/, reads DATABASE_URL from .env):
//
//	go run ./cmd/backfill-email-features [-batch 100] [-dry-run]
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"argus_be/src/config"
	"argus_be/src/database"
	emailDAO "argus_be/src/database/DAO/email"
	"argus_be/src/database/models"
	"argus_be/src/signals/email"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// report summarizes a backfill run.
type report struct {
	Processed int
	Upserted  int
	Batches   int
	Failures  []failure
}

// failure is an account whose email could not be analyzed.
type failure struct {
	AccountID uuid.UUID
	Err       error
}

func main() {
	batchSize := flag.Int("batch", 100, "accounts read and upserted per batch")
	dryRun := flag.Bool("dry-run", false, "compute the features without writing them")
	flag.Parse()

	if err := config.LoadConfig(); err != nil {
		log.Fatal(err)
	}
	if err := database.Connect(); err != nil {
		log.Fatal(err)
	}
	defer database.Close()

	r, err := backfill(database.DB, *batchSize, *dryRun)
	fmt.Printf("processed=%d upserted=%d batches=%d failures=%d dry_run=%v\n", r.Processed, r.Upserted, r.Batches, len(r.Failures), *dryRun)
	for _, f := range r.Failures {
		fmt.Printf("failed account %s: %v\n", f.AccountID, f.Err)
	}
	if err != nil {
		log.Fatal(err)
	}
	if len(r.Failures) > 0 {
		os.Exit(1)
	}
}

// backfill walks the accounts by ID in batches (keyset pagination), extracts
// the features of each email and upserts each batch in one statement.
// Accounts whose email cannot be analyzed are reported and skipped; a
// database error stops the run (batches already written stay written, and a
// rerun completes them).
func backfill(db *gorm.DB, batchSize int, dryRun bool) (report, error) {
	r := report{}
	after := uuid.Nil
	for {
		accounts, err := accountBatch(db, after, batchSize)
		if err != nil || len(accounts) == 0 {
			return r, err
		}
		after = accounts[len(accounts)-1].ID
		r.Batches++

		features := batchFeatures(accounts, &r)
		if !dryRun {
			if err := emailDAO.UpsertEmailFeatures(db, features); err != nil {
				return r, err
			}
			r.Upserted += len(features)
		}
	}
}

// accountBatch returns the ID and email of the next accounts after the
// given ID, in ID order.
func accountBatch(db *gorm.DB, after uuid.UUID, size int) ([]models.Account, error) {
	accounts := []models.Account{}
	err := db.Select("id", "email").Where("id > ?", after).Order("id").Limit(size).Find(&accounts).Error
	return accounts, err
}

// batchFeatures extracts the features of each account, recording failures.
func batchFeatures(accounts []models.Account, r *report) []models.AccountEmailFeature {
	features := make([]models.AccountEmailFeature, 0, len(accounts))
	for _, account := range accounts {
		r.Processed++
		f, err := email.Extract(account.Email)
		if err != nil {
			r.Failures = append(r.Failures, failure{account.ID, err})
			continue
		}
		features = append(features, *emailDAO.FromFeatures(account.ID, f))
	}
	return features
}
