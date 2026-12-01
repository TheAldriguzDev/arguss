package emailDAO

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/signals/email"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// randomLetters returns n random lowercase letters, so test handles never
// collide with existing records.
func randomLetters(n int) string {
	var b strings.Builder
	for b.Len() < n {
		for _, c := range strings.ReplaceAll(uuid.NewString(), "-", "") {
			if b.Len() == n {
				break
			}
			if c >= '0' && c <= '9' {
				c += 'g' - '0' // digits become g..p
			}
			b.WriteRune(c)
		}
	}
	return b.String()
}

// withFeatures creates an account whose email features are those of address.
func withFeatures(t *testing.T, tx *gorm.DB, address string) *models.AccountEmailFeature {
	t.Helper()
	f, err := email.Extract(address)
	if err != nil {
		t.Fatal(err)
	}
	features := FromFeatures(testdb.Account(t, tx).ID, f)
	if err := CreateEmailFeatures(tx, features); err != nil {
		t.Fatal(err)
	}
	return features
}

// sorted returns the strings in increasing order.
func sorted(s ...string) []string {
	slices.Sort(s)
	return s
}

// candidateIDs returns the candidate account IDs, in order.
func candidateIDs(candidates []models.AccountEmailFeature) []uuid.UUID {
	ids := []uuid.UUID{}
	for _, c := range candidates {
		ids = append(ids, c.AccountID)
	}
	return ids
}

func TestEmailFeaturesPersistence(t *testing.T) {
	tx := testdb.Begin(t)
	stem := randomLetters(8)
	created := withFeatures(t, tx, "José."+stem+"007+shop@GoogleMail.com")

	stored, err := GetEmailFeaturesByAccountID(tx, created.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	got := ToFeatures(*stored)
	want := email.Features{
		CanonicalEmail:   "josé" + stem + "007@gmail.com",
		Domain:           "gmail.com",
		Handle:           "josé." + stem + "007",
		NormalizedHandle: "josé" + stem + "007",
		AlphabeticStem:   "josé" + stem,
		AlphabeticTokens: []string{"josé", stem},
		NumericTokens:    []string{"007"},
		TokenKey:         strings.Join(sorted("josé", stem), "|"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if stored.CreatedAt.IsZero() || stored.UpdatedAt.IsZero() {
		t.Fatalf("timestamps not set: %+v", stored)
	}
}

// Text arrays round-trip exactly, including empty arrays and characters that
// must be quoted in PostgreSQL array literals; empty features are NULL.
func TestEmailFeaturesTextArrays(t *testing.T) {
	tx := testdb.Begin(t)
	account := testdb.Account(t, tx)
	tokens := models.TextArray{"a,b", `q"uote`, "back\\slash", "{brace}", "NULL", "ü"}
	features := &models.AccountEmailFeature{
		AccountID: account.ID, CanonicalEmail: "x@example.com", Domain: "example.com", Handle: "x",
		AlphabeticTokens: tokens, NumericTokens: nil,
	}
	if err := CreateEmailFeatures(tx, features); err != nil {
		t.Fatal(err)
	}

	stored, err := GetEmailFeaturesByAccountID(tx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stored.AlphabeticTokens, tokens) || stored.NumericTokens == nil || len(stored.NumericTokens) != 0 {
		t.Fatalf("arrays %#v %#v", stored.AlphabeticTokens, stored.NumericTokens)
	}
	if stored.NormalizedHandle != nil || stored.AlphabeticStem != nil || stored.TokenKey != nil {
		t.Fatalf("empty features must be NULL: %+v", stored)
	}

	var literal string
	if err := tx.Raw("SELECT numeric_tokens::text FROM account_email_features WHERE account_id = ?", account.ID).Scan(&literal).Error; err != nil {
		t.Fatal(err)
	}
	if literal != "{}" {
		t.Fatalf("numeric_tokens = %s", literal)
	}
}

func TestGetEmailFeaturesMissing(t *testing.T) {
	tx := testdb.Begin(t)
	if _, err := GetEmailFeaturesByAccountID(tx, uuid.New()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestUpsertEmailFeaturesIdempotent(t *testing.T) {
	tx := testdb.Begin(t)
	account := testdb.Account(t, tx)
	f, _ := email.Extract(randomLetters(8) + "@outlook.com")

	for range 2 {
		if err := UpsertEmailFeatures(tx, []models.AccountEmailFeature{*FromFeatures(account.ID, f)}); err != nil {
			t.Fatal(err)
		}
	}
	// Rewriting with new features updates the same row.
	g, _ := email.Extract(randomLetters(8) + "@mailinator.com")
	if err := UpsertEmailFeatures(tx, []models.AccountEmailFeature{*FromFeatures(account.ID, g)}); err != nil {
		t.Fatal(err)
	}

	var count int64
	tx.Model(&models.AccountEmailFeature{}).Where("account_id = ?", account.ID).Count(&count)
	stored, err := GetEmailFeaturesByAccountID(tx, account.ID)
	if err != nil || count != 1 || ToFeatures(*stored).CanonicalEmail != g.CanonicalEmail || !stored.IsDisposable {
		t.Fatalf("count=%d stored=%+v err=%v", count, stored, err)
	}
	if err := UpsertEmailFeatures(tx, nil); err != nil {
		t.Fatal(err)
	}
}

func TestGetEmailCandidatesExact(t *testing.T) {
	tx := testdb.Begin(t)
	first, last := randomLetters(7), randomLetters(7)
	current := withFeatures(t, tx, first+"."+last+"1969+a@gmail.com")

	canonical := withFeatures(t, tx, first+last+"1969+b@googlemail.com")
	handle := withFeatures(t, tx, first+"_"+last+"1969@outlook.com")
	stem := withFeatures(t, tx, first+last+"77@yahoo.com")
	token := withFeatures(t, tx, last+"-"+first+"@yahoo.com")
	withFeatures(t, tx, randomLetters(12)+"@gmail.com") // unrelated

	candidates, truncated, err := GetEmailCandidates(tx, current, 50)
	if err != nil || truncated {
		t.Fatalf("err=%v truncated=%v", err, truncated)
	}
	got := map[uuid.UUID]bool{}
	for _, id := range candidateIDs(candidates) {
		got[id] = true
	}
	if len(got) != 4 || !got[canonical.AccountID] || !got[handle.AccountID] || !got[stem.AccountID] || !got[token.AccountID] {
		t.Fatalf("candidates %v", candidateIDs(candidates))
	}
	// Canonical matches come first; the current account is excluded.
	if candidates[0].AccountID != canonical.AccountID || got[current.AccountID] {
		t.Fatalf("order %v", candidateIDs(candidates))
	}
}

func TestGetEmailCandidatesFuzzy(t *testing.T) {
	tx := testdb.Begin(t)
	stem := randomLetters(10)
	current := withFeatures(t, tx, stem+"@gmail.com")
	similar := withFeatures(t, tx, stem+"x@outlook.com") // one extra letter
	distant := withFeatures(t, tx, stem[:4]+randomLetters(6)+"@outlook.com")

	// The distant handle is below the 0.5 retrieval threshold (above the
	// pg_trgm default of 0.3 or not, it must not be returned).
	var sim float64
	tx.Raw("SELECT extensions.similarity(?, ?)", *current.NormalizedHandle, *distant.NormalizedHandle).Scan(&sim)
	if sim >= CandidateSimilarityThreshold {
		t.Skipf("random handles too similar (%.2f)", sim)
	}

	candidates, _, err := GetEmailCandidates(tx, current, 50)
	if err != nil {
		t.Fatal(err)
	}
	if ids := candidateIDs(candidates); len(ids) != 1 || ids[0] != similar.AccountID {
		t.Fatalf("candidates %v, want only %s (distant similarity %.2f)", ids, similar.AccountID, sim)
	}

	// The threshold is local to the transaction.
	var threshold string
	tx.Raw("SELECT current_setting('pg_trgm.similarity_threshold')").Scan(&threshold)
	if threshold != "0.5" {
		t.Fatalf("threshold in transaction = %s", threshold)
	}
}

// The threshold set by a committed transaction does not leak to later ones.
func TestCandidateThresholdDoesNotLeak(t *testing.T) {
	db := testdb.Connect(t)
	current := &models.AccountEmailFeature{AccountID: uuid.New(), CanonicalEmail: "none@" + randomLetters(8) + ".test",
		NormalizedHandle: new(randomLetters(8))}
	if err := db.Transaction(func(tx *gorm.DB) error {
		_, _, err := GetEmailCandidates(tx, current, 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for range 3 { // several pooled connections
		var threshold string
		if err := db.Raw("SELECT current_setting('pg_trgm.similarity_threshold', true)").Scan(&threshold).Error; err != nil {
			t.Fatal(err)
		}
		if threshold == "0.5" {
			t.Fatalf("threshold leaked: %s", threshold)
		}
	}
}

func TestGetEmailCandidatesLimit(t *testing.T) {
	tx := testdb.Begin(t)
	stem := randomLetters(10)
	current := withFeatures(t, tx, stem+"@gmail.com")

	// Canonical matches are never limited.
	var canonical []uuid.UUID
	for i := range 3 {
		canonical = append(canonical, withFeatures(t, tx, stem+"+"+string(rune('a'+i))+"@gmail.com").AccountID)
	}
	// Weaker candidates: exact handle first, then by similarity.
	exact := withFeatures(t, tx, stem+"@outlook.com")
	close1 := withFeatures(t, tx, stem+"q@outlook.com")
	withFeatures(t, tx, stem+"qqq@outlook.com")
	withFeatures(t, tx, stem+"qqqqq@outlook.com")

	candidates, truncated, err := GetEmailCandidates(tx, current, 2)
	if err != nil || !truncated {
		t.Fatalf("err=%v truncated=%v", err, truncated)
	}
	ids := candidateIDs(candidates)
	if len(ids) != 5 {
		t.Fatalf("candidates %v", ids)
	}
	got := map[uuid.UUID]bool{ids[0]: true, ids[1]: true, ids[2]: true}
	for _, id := range canonical {
		if !got[id] {
			t.Fatalf("canonical match %s missing: %v", id, ids)
		}
	}
	if ids[3] != exact.AccountID || ids[4] != close1.AccountID {
		t.Fatalf("weaker candidates %v, want %s then %s", ids[3:], exact.AccountID, close1.AccountID)
	}

	if _, truncated, _ := GetEmailCandidates(tx, current, 4); truncated {
		t.Fatal("limit 4 truncated 4 weaker candidates")
	}
}

// Missing features never match: accounts whose handle, stem and token key
// are NULL are found only through the canonical email.
func TestGetEmailCandidatesMissingFeatures(t *testing.T) {
	tx := testdb.Begin(t)
	domain := randomLetters(8) + ".test"
	current := withFeatures(t, tx, "._-@"+domain)
	other := withFeatures(t, tx, "-._@"+domain)
	same := withFeatures(t, tx, "._-@"+domain+".") // same canonical email

	if current.NormalizedHandle != nil || current.AlphabeticStem != nil || current.TokenKey != nil {
		t.Fatalf("expected NULL features: %+v", current)
	}
	candidates, truncated, err := GetEmailCandidates(tx, current, 50)
	if err != nil || truncated {
		t.Fatal(err)
	}
	for _, c := range candidates {
		if c.AccountID == other.AccountID {
			t.Fatalf("NULL features matched: %v", candidateIDs(candidates))
		}
	}
	if len(candidates) != 1 || candidates[0].AccountID != same.AccountID {
		t.Fatalf("candidates %v", candidateIDs(candidates))
	}

	// An account with features never matches the NULL features of others.
	withHandle := withFeatures(t, tx, randomLetters(8)+"@"+domain)
	candidates, _, err = GetEmailCandidates(tx, withHandle, 50)
	if err != nil || len(candidates) != 0 {
		t.Fatalf("candidates %v err=%v", candidateIDs(candidates), err)
	}
}

func TestCanonicalEmailLookups(t *testing.T) {
	tx := testdb.Begin(t)
	stem := randomLetters(10)
	a := withFeatures(t, tx, stem[:4]+"."+stem[4:]+"@gmail.com")
	b := withFeatures(t, tx, stem+"+promo@googlemail.com") // same canonical email as a
	similar := withFeatures(t, tx, stem+"1@gmail.com")     // similar, never an exact match
	other := withFeatures(t, tx, randomLetters(10)+"@outlook.com")
	if a.CanonicalEmail != b.CanonicalEmail || a.CanonicalEmail == similar.CanonicalEmail {
		t.Fatalf("fixture canonical emails %q %q %q", a.CanonicalEmail, b.CanonicalEmail, similar.CanonicalEmail)
	}

	// Canonical emails of the requested accounts only, other fields empty.
	got, err := GetCanonicalEmailsByAccountIDs(tx, []uuid.UUID{a.AccountID, other.AccountID, uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[uuid.UUID]string{}
	for _, f := range got {
		if f.Handle != "" || f.Domain != "" {
			t.Fatalf("unexpected columns read: %+v", f)
		}
		pairs[f.AccountID] = f.CanonicalEmail
	}
	if len(got) != 2 || pairs[a.AccountID] != a.CanonicalEmail || pairs[other.AccountID] != other.CanonicalEmail {
		t.Fatalf("got %+v", got)
	}

	// Exact canonical matches only; empty emails are ignored.
	got, err = GetAccountsByCanonicalEmails(tx, []string{a.CanonicalEmail, ""})
	if err != nil {
		t.Fatal(err)
	}
	if ids := candidateIDs(got); !reflect.DeepEqual(sortedIDs(ids), sortedIDs([]uuid.UUID{a.AccountID, b.AccountID})) {
		t.Fatalf("got %v want a and b only", ids)
	}

	for _, input := range [][]string{nil, {}, {""}} {
		got, err := GetAccountsByCanonicalEmails(nil, input) // a nil tx would panic if queried
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %#v err=%v, want empty slice", got, err)
		}
	}
	for _, input := range [][]uuid.UUID{nil, {}} {
		got, err := GetCanonicalEmailsByAccountIDs(nil, input)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("got %#v err=%v, want empty slice", got, err)
		}
	}
}

// sortedIDs returns the IDs in increasing string order.
func sortedIDs(ids []uuid.UUID) []string {
	s := []string{}
	for _, id := range ids {
		s = append(s, id.String())
	}
	return sorted(s...)
}
