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

// statusRow is the comparable part of a status row.
type statusRow struct {
	account uuid.UUID
	status  string
}

func TestGetRedemptionStatusesByAccounts(t *testing.T) {
	tx := testdb.Begin(t)
	approved, pending, denied, both, other, none, outsider :=
		testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx),
		testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx)
	promotion, otherPromotion := testdb.Promotion(t, tx, true), testdb.Promotion(t, tx, true)

	redeem(t, tx, approved.ID, promotion.ID, "approved")
	// Repeated suspicious attempts collapse into one row.
	redeem(t, tx, pending.ID, promotion.ID, "pending_review")
	redeem(t, tx, pending.ID, promotion.ID, "pending_review")
	redeem(t, tx, pending.ID, promotion.ID, "pending_review")
	redeem(t, tx, denied.ID, promotion.ID, "denied")
	// Both statuses are returned; precedence is the engine's decision.
	redeem(t, tx, both.ID, promotion.ID, "pending_review")
	redeem(t, tx, both.ID, promotion.ID, "approved")
	redeem(t, tx, other.ID, otherPromotion.ID, "approved")     // wrong promotion
	redeem(t, tx, outsider.ID, promotion.ID, "pending_review") // account not requested

	requested := []uuid.UUID{approved.ID, pending.ID, denied.ID, both.ID, other.ID, none.ID}
	rows, err := GetRedemptionStatusesByAccounts(tx, requested, promotion.ID)
	if err != nil {
		t.Fatal(err)
	}

	got := map[statusRow]int{}
	for _, r := range rows {
		if r.PromotionID != promotion.ID || r.ID != uuid.Nil {
			t.Fatalf("unexpected row %+v", r)
		}
		got[statusRow{r.AccountID, r.Status}]++
	}
	want := map[statusRow]int{
		{approved.ID, "approved"}: 1, {pending.ID, "pending_review"}: 1, {denied.ID, "denied"}: 1,
		{both.ID, "pending_review"}: 1, {both.ID, "approved"}: 1,
	}
	if !reflect.DeepEqual(got, want) || len(rows) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}

	// Accounts without redemptions of the promotion return an empty slice.
	rows, err = GetRedemptionStatusesByAccounts(tx, []uuid.UUID{none.ID, other.ID}, promotion.ID)
	if err != nil || rows == nil || len(rows) != 0 {
		t.Fatalf("got %#v err=%v, want empty slice", rows, err)
	}
}

// An empty account list must not query all redemptions (a nil tx would panic).
func TestGetRedemptionStatusesByAccountsEmptyInput(t *testing.T) {
	for _, accountIDs := range [][]uuid.UUID{nil, {}} {
		rows, err := GetRedemptionStatusesByAccounts(nil, accountIDs, uuid.New())
		if err != nil || rows == nil || len(rows) != 0 {
			t.Fatalf("got %#v err=%v, want empty slice", rows, err)
		}
	}
}
