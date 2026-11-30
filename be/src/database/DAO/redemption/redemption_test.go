package redemptionDAO

import (
	"encoding/json"
	"reflect"
	"testing"

	"argus_be/src/database/models"
	"argus_be/src/database/testdb"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// redeem stores a redemption of the promotion with the given status.
func redeem(t *testing.T, tx *gorm.DB, accountID, promotionID uuid.UUID, status string) models.Redemption {
	t.Helper()
	observation := testdb.Observation(t, tx, accountID, "redeem", nil, nil)

	redemption := models.Redemption{
		AccountID:     accountID,
		PromotionID:   promotionID,
		ObservationID: observation.ID,
		RiskScore:     10,
		Status:        status,
	}
	if err := CreateRedemption(tx, &redemption); err != nil {
		t.Fatal(err)
	}
	return redemption
}

// sameJSON compares two JSON documents semantically (jsonb reformats them).
func sameJSON(t *testing.T, got, want json.RawMessage) bool {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("invalid JSON %q: %v", got, err)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(g, w)
}

func TestCreateRedemptionJSONB(t *testing.T) {
	tx := testdb.Begin(t)
	account := testdb.Account(t, tx)
	promotion := testdb.Promotion(t, tx, true)
	observation := testdb.Observation(t, tx, account.ID, "redeem", nil, nil)

	reasons := json.RawMessage(`["Device cookie matches another account"]`)
	linked := json.RawMessage(`[{"accountId":"` + uuid.NewString() + `","signals":["deviceCookieId"]}]`)
	redemption := models.Redemption{
		AccountID: account.ID, PromotionID: promotion.ID, ObservationID: observation.ID,
		RiskScore: 60, Status: "pending_review",
		Reasons: reasons, PotentialLinkedAccounts: linked,
	}
	if err := CreateRedemption(tx, &redemption); err != nil {
		t.Fatal(err)
	}

	var stored models.Redemption
	if err := tx.First(&stored, "id = ?", redemption.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !sameJSON(t, stored.Reasons, reasons) || !sameJSON(t, stored.PotentialLinkedAccounts, linked) {
		t.Fatalf("JSONB round trip failed: reasons=%s linked=%s", stored.Reasons, stored.PotentialLinkedAccounts)
	}
}

func TestCreateRedemptionJSONBDefaults(t *testing.T) {
	tx := testdb.Begin(t)
	account := testdb.Account(t, tx)
	promotion := testdb.Promotion(t, tx, true)

	// Nil JSON fields are omitted from the INSERT, so the '[]' default applies.
	redemption := redeem(t, tx, account.ID, promotion.ID, "denied")
	empty := json.RawMessage(`[]`)
	if !sameJSON(t, redemption.Reasons, empty) || !sameJSON(t, redemption.PotentialLinkedAccounts, empty) {
		t.Fatalf("defaults not applied: reasons=%s linked=%s", redemption.Reasons, redemption.PotentialLinkedAccounts)
	}
}

func TestHasApprovedRedemption(t *testing.T) {
	tx := testdb.Begin(t)
	approved, denied := testdb.Account(t, tx), testdb.Account(t, tx)
	promotion, other := testdb.Promotion(t, tx, true), testdb.Promotion(t, tx, true)
	redeem(t, tx, approved.ID, promotion.ID, "approved")
	redeem(t, tx, denied.ID, promotion.ID, "denied")
	redeem(t, tx, denied.ID, promotion.ID, "pending_review")

	cases := []struct {
		name                   string
		accountID, promotionID uuid.UUID
		want                   bool
	}{
		{"approved", approved.ID, promotion.ID, true},
		{"only denied or pending", denied.ID, promotion.ID, false},
		{"different promotion", approved.ID, other.ID, false},
		{"unknown account", uuid.New(), promotion.ID, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := HasApprovedRedemption(tx, tc.accountID, tc.promotionID)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestGetApprovedRedemptionsByAccounts(t *testing.T) {
	tx := testdb.Begin(t)
	a, b, c, outsider := testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx)
	promotion, other := testdb.Promotion(t, tx, true), testdb.Promotion(t, tx, true)

	want := redeem(t, tx, a.ID, promotion.ID, "approved")
	redeem(t, tx, b.ID, promotion.ID, "denied")          // wrong status
	redeem(t, tx, c.ID, other.ID, "approved")            // wrong promotion
	redeem(t, tx, outsider.ID, promotion.ID, "approved") // account not requested

	redemptions, err := GetApprovedRedemptionsByAccounts(tx, []uuid.UUID{a.ID, b.ID, c.ID}, promotion.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(redemptions) != 1 || redemptions[0].ID != want.ID {
		t.Fatalf("got %+v want only %s", redemptions, want.ID)
	}

	// Accounts without approved redemptions return an empty slice.
	redemptions, err = GetApprovedRedemptionsByAccounts(tx, []uuid.UUID{b.ID, uuid.New()}, promotion.ID)
	if err != nil || redemptions == nil || len(redemptions) != 0 {
		t.Fatalf("got %#v err=%v, want empty slice", redemptions, err)
	}
}

// An empty account list must not query all redemptions (a nil tx would panic).
func TestGetApprovedRedemptionsByAccountsEmptyInput(t *testing.T) {
	for _, accountIDs := range [][]uuid.UUID{nil, {}} {
		redemptions, err := GetApprovedRedemptionsByAccounts(nil, accountIDs, uuid.New())
		if err != nil || redemptions == nil || len(redemptions) != 0 {
			t.Fatalf("got %#v err=%v, want empty slice", redemptions, err)
		}
	}
}
