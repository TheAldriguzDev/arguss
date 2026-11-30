package promotionDAO

import (
	"errors"
	"testing"

	"argus_be/src/database/testdb"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestGetActivePromotions(t *testing.T) {
	tx := testdb.Begin(t)
	active := testdb.Promotion(t, tx, true)
	inactive := testdb.Promotion(t, tx, false)

	promotions, err := GetActivePromotions(tx)
	if err != nil {
		t.Fatal(err)
	}

	found := map[uuid.UUID]bool{}
	for _, p := range promotions {
		if p.Active == nil || !*p.Active {
			t.Fatalf("inactive promotion returned: %+v", p)
		}
		found[p.ID] = true
	}
	if !found[active.ID] || found[inactive.ID] {
		t.Fatalf("active found=%v inactive found=%v", found[active.ID], found[inactive.ID])
	}
}

func TestGetActivePromotionsEmpty(t *testing.T) {
	tx := testdb.Begin(t)
	// Rolled back at the end of the test.
	if err := tx.Exec("UPDATE promotions SET active = false").Error; err != nil {
		t.Fatal(err)
	}

	promotions, err := GetActivePromotions(tx)
	if err != nil {
		t.Fatal(err)
	}
	if promotions == nil || len(promotions) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", promotions)
	}
}

func TestGetPromotionByCode(t *testing.T) {
	tx := testdb.Begin(t)
	created := testdb.Promotion(t, tx, false)

	promotion, err := GetPromotionByCode(tx, created.Code)
	if err != nil {
		t.Fatal(err)
	}
	if promotion.ID != created.ID || promotion.Code != created.Code {
		t.Fatalf("got %+v want %+v", promotion, created)
	}
}

func TestGetPromotionByCodeMissing(t *testing.T) {
	tx := testdb.Begin(t)

	promotion, err := GetPromotionByCode(tx, "MISSING-"+uuid.NewString())
	if !errors.Is(err, gorm.ErrRecordNotFound) || promotion != nil {
		t.Fatalf("got promotion=%v err=%v, want ErrRecordNotFound", promotion, err)
	}
}
