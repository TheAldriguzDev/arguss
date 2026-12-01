package main

import (
	"testing"

	emailDAO "argus_be/src/database/DAO/email"
	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/signals/email"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// The backfill runs over the whole accounts table inside a rolled-back
// transaction: running it twice gives the same rows, and an email that
// cannot be analyzed is reported without stopping the run.
func TestBackfillIdempotent(t *testing.T) {
	tx := testdb.Begin(t)
	suffix := uuid.NewString()[:8]
	valid := models.Account{FirstName: "Backfill", LastName: "Synthetic", Email: "mar.co" + suffix + "+x@googlemail.com", PasswordHash: "not-a-real-hash"}
	invalid := models.Account{FirstName: "Backfill", LastName: "Synthetic", Email: "no-at-sign-" + suffix, PasswordHash: "not-a-real-hash"}
	for _, a := range []*models.Account{&valid, &invalid} {
		if err := tx.Create(a).Error; err != nil {
			t.Fatal(err)
		}
	}

	var accounts int64
	tx.Model(&models.Account{}).Count(&accounts)

	snapshots := []map[uuid.UUID]string{}
	for range 2 {
		r, err := backfill(tx, 7, false) // small batches: several pages
		if err != nil {
			t.Fatal(err)
		}
		if r.Processed != int(accounts) || r.Upserted+len(r.Failures) != r.Processed || r.Batches < 2 {
			t.Fatalf("report %+v for %d accounts", r, accounts)
		}
		if !failed(r, invalid.ID) || failed(r, valid.ID) {
			t.Fatalf("failures %+v", r.Failures)
		}
		snapshots = append(snapshots, featureSnapshot(t, tx))
	}

	if len(snapshots[0]) != len(snapshots[1]) || len(snapshots[0]) == 0 {
		t.Fatalf("rows %d then %d", len(snapshots[0]), len(snapshots[1]))
	}
	for id, row := range snapshots[0] {
		if snapshots[1][id] != row {
			t.Fatalf("account %s changed: %s -> %s", id, row, snapshots[1][id])
		}
	}

	// Same features as at signup.
	stored, err := emailDAO.GetEmailFeaturesByAccountID(tx, valid.ID)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := email.Extract(valid.Email)
	if got := emailDAO.ToFeatures(*stored); got.CanonicalEmail != "marco"+suffix+"@gmail.com" || got.CanonicalEmail != want.CanonicalEmail || got.TokenKey != want.TokenKey {
		t.Fatalf("features %+v", got)
	}
}

func TestBackfillDryRunWritesNothing(t *testing.T) {
	tx := testdb.Begin(t)
	account := testdb.Account(t, tx)
	r, err := backfill(tx, 100, true)
	if err != nil || r.Upserted != 0 || r.Processed == 0 {
		t.Fatalf("report %+v err=%v", r, err)
	}
	if _, err := emailDAO.GetEmailFeaturesByAccountID(tx, account.ID); err == nil {
		t.Fatal("dry run wrote features")
	}
}

// failed reports whether the account is among the failures.
func failed(r report, id uuid.UUID) bool {
	for _, f := range r.Failures {
		if f.AccountID == id {
			return true
		}
	}
	return false
}

// featureSnapshot returns every stored feature row as text, without
// timestamps (updated_at changes on every upsert).
func featureSnapshot(t *testing.T, tx *gorm.DB) map[uuid.UUID]string {
	t.Helper()
	var rows []struct {
		AccountID uuid.UUID
		Row       string
	}
	err := tx.Raw(`SELECT account_id, concat_ws(' ', is_disposable, canonical_email, domain, handle, normalized_handle,
		alphabetic_stem, alphabetic_tokens::text, numeric_tokens::text, token_key) AS row FROM account_email_features`).Scan(&rows).Error
	if err != nil {
		t.Fatal(err)
	}
	snapshot := map[uuid.UUID]string{}
	for _, r := range rows {
		snapshot[r.AccountID] = r.Row
	}
	return snapshot
}
