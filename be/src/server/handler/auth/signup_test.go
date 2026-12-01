package auth

import (
	"errors"
	"testing"

	emailDAO "argus_be/src/database/DAO/email"
	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/signals/email"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// signupAccount returns an unsaved synthetic account with the address.
func signupAccount(address string) *models.Account {
	return &models.Account{FirstName: "Signup", LastName: "Synthetic", Email: address, PasswordHash: "not-a-real-hash"}
}

// extract returns the features of the address or fails the test.
func extract(t *testing.T, address string) email.Features {
	t.Helper()
	f, err := email.Extract(address)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// signupObservation returns an unsaved signup observation.
func signupObservation() *models.Observation {
	device, local := uuid.New(), uuid.New()
	return &models.Observation{EventType: "signup", DeviceCookieID: &device, LocalStorageID: &local}
}

func TestPersistSignup(t *testing.T) {
	tx := testdb.Begin(t)
	suffix := uuid.NewString()[:8]
	// Accounts sharing a canonical email, and a disposable one, are created.
	for _, address := range []string{"mar.co" + suffix + "@gmail.com", "marco" + suffix + "+x@gmail.com", "x" + suffix + "@mailinator.com"} {
		account, observation := signupAccount(address), signupObservation()
		if err := persistSignup(tx, account, extract(t, address), observation); err != nil {
			t.Fatalf("%s: %v", address, err)
		}

		stored, err := emailDAO.GetEmailFeaturesByAccountID(tx, account.ID)
		if err != nil {
			t.Fatal(err)
		}
		features := emailDAO.ToFeatures(*stored)
		if features.CanonicalEmail != extract(t, address).CanonicalEmail || features.IsDisposable != extract(t, address).IsDisposable {
			t.Fatalf("stored %+v", features)
		}
		// The authentication email is unchanged.
		var saved models.Account
		if err := tx.First(&saved, "id = ?", account.ID).Error; err != nil || saved.Email != address {
			t.Fatalf("account email %q, want %q (%v)", saved.Email, address, err)
		}
		if observation.AccountID != account.ID || observation.ID == uuid.Nil {
			t.Fatalf("observation %+v", observation)
		}
	}
}

// A failure of any write rolls back the account and everything stored with
// it. The transactions are real (committed on success), so the test checks
// the committed state.
func TestPersistSignupRollback(t *testing.T) {
	db := testdb.Connect(t)
	invalidFeatures := email.Features{CanonicalEmail: "bad\xff@example.com", Domain: "example.com", Handle: "bad\xff"}
	invalidObservation := &models.Observation{EventType: "not-an-event"}

	cases := []struct {
		name        string
		features    func(address string) email.Features
		observation *models.Observation
	}{
		{"email features fail (invalid UTF-8)", func(string) email.Features { return invalidFeatures }, signupObservation()},
		{"observation fails (event type check)", func(address string) email.Features { return extract(t, address) }, invalidObservation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			address := "rollback-" + uuid.NewString() + "@argus.test"
			account := signupAccount(address)
			err := db.Transaction(func(tx *gorm.DB) error {
				return persistSignup(tx, account, tc.features(address), tc.observation)
			})
			if err == nil {
				t.Fatal("expected an error")
			}
			t.Logf("signup failed as expected: %v", err)

			var accounts, features int64
			db.Model(&models.Account{}).Where("email = ?", address).Count(&accounts)
			if account.ID != uuid.Nil {
				db.Model(&models.AccountEmailFeature{}).Where("account_id = ?", account.ID).Count(&features)
			}
			if accounts != 0 || features != 0 {
				t.Fatalf("not rolled back: %d accounts, %d features", accounts, features)
			}
			if _, err := emailDAO.GetEmailFeaturesByAccountID(db, account.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
				t.Fatalf("features persisted: %v", err)
			}
		})
	}
}
