package detection

import (
	"encoding/json"
	"reflect"
	"testing"

	"argus_be/src/database/models"
	"argus_be/src/signals/email"

	"github.com/google/uuid"
)

// emailFeatures extracts the features of an address or fails the test.
func emailFeatures(t *testing.T, address string) email.Features {
	t.Helper()
	f, err := email.Extract(address)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// emailLink returns the email-linked account of the candidate address, or
// fails when it is not linked.
func emailLink(t *testing.T, currentAddress string, accountID uuid.UUID, address string) LinkedAccount {
	t.Helper()
	linked := FindEmailLinkedAccounts(current, emailFeatures(t, currentAddress),
		[]EmailCandidate{{accountID, emailFeatures(t, address)}})
	if len(linked) != 1 {
		t.Fatalf("%s and %s not linked", currentAddress, address)
	}
	return linked[0]
}

func TestEmailScore(t *testing.T) {
	cases := []struct {
		name, a, b string
		want       int
	}{
		{"canonical", "mar.co@gmail.com", "marco@gmail.com", CanonicalEmailScore},
		{"canonical outranks the rest", "marco.rossi+1@outlook.com", "marco.rossi+2@outlook.com", CanonicalEmailScore},
		{"handle", "marcorossi69@gmail.com", "marcorossi69@outlook.com", EmailHandleScore},
		{"stem and numbers", "marco.rossi1969@gmail.com", "marco.rossi69@outlook.com", EmailStemNumericScore},
		{"tokens", "marco.rossi@gmail.com", "rossi.marco@yahoo.com", EmailTokenScore},
		{"stem", "marco.rossi1985@gmail.com", "marcorossi.1969@outlook.com", EmailStemScore},
		{"fuzzy", "marcorossi@gmail.com", "marcorossii@outlook.com", 41}, // 0.909 -> 30 + 0.545*20
		{"numbers alone", "giulia1969@gmail.com", "tommaso1969@gmail.com", 0},
		{"same domain alone", "giulia.verdi@company.com", "tommaso.neri@company.com", 0},
		{"disposable alone", "giulia.verdi@mailinator.com", "tommaso.neri@mailinator.com", 0},
		{"generic handle", "info@a.com", "info@b.com", 0},
		{"short handle", "marco@yahoo.com", "marco@outlook.com", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, explanation := emailScore(email.Compare(emailFeatures(t, tc.a), emailFeatures(t, tc.b)))
			if got != tc.want || explanation == "" {
				t.Fatalf("score %d (%q), want %d", got, explanation, tc.want)
			}
		})
	}
}

func TestFuzzyEmailScore(t *testing.T) {
	fuzzy := func(handle, stem float64) email.Comparison {
		return email.Comparison{
			Signals:          []string{email.SignalHandleSimilarity, email.SignalStemSimilarity},
			HandleSimilarity: &handle, StemSimilarity: &stem,
		}
	}
	cases := []struct {
		c    email.Comparison
		want int
	}{
		{fuzzy(0.8, 0.8), FuzzyEmailMinScore},
		{fuzzy(0.9, 0.85), 40},
		{fuzzy(0.85, 0.999), 50},
		{email.Comparison{}, 0},
	}
	for _, tc := range cases {
		if got := fuzzyEmailScore(tc.c); got != tc.want {
			t.Errorf("fuzzyEmailScore(%+v) = %d, want %d", tc.c, got, tc.want)
		}
	}
	// Similarity values without a fuzzy signal (below the threshold) score 0.
	low := 0.7
	if got := fuzzyEmailScore(email.Comparison{HandleSimilarity: &low, StemSimilarity: &low}); got != 0 {
		t.Fatalf("got %d", got)
	}
}

func TestFindEmailLinkedAccounts(t *testing.T) {
	candidates := []EmailCandidate{
		{accountC, emailFeatures(t, "rossi.marco@yahoo.com")},            // tokens: 50
		{accountA, emailFeatures(t, "marco.rossi1969+x@googlemail.com")}, // canonical: 95
		{accountB, emailFeatures(t, "marco.verdi@gmail.com")},            // weak: not linked
		{current, emailFeatures(t, "marco.rossi1969@gmail.com")},         // current account
		{accountA, emailFeatures(t, "marco.rossi1969@gmail.com")},        // repeated candidate
		{accountD, emailFeatures(t, "info@gmail.com")},                   // generic: not linked
	}
	linked := FindEmailLinkedAccounts(current, emailFeatures(t, "marco.rossi1969@gmail.com"), candidates)

	if got := LinkedAccountIDs(linked); !reflect.DeepEqual(got, []uuid.UUID{accountA, accountC}) {
		t.Fatalf("linked %v", got)
	}
	a := linked[0]
	if a.CorrelationType != CorrelationEmail || a.Depth != 0 || len(a.Path) != 0 || a.Path == nil || a.PathEvidence != nil {
		t.Fatalf("email-only account %+v", a)
	}
	if a.EmailEvidence.Score != CanonicalEmailScore || a.EmailEvidence.Explanation != canonicalEmailExplanation ||
		!reflect.DeepEqual(a.MatchingSignals, a.EmailEvidence.Signals) || a.MatchingSignals[0] != SignalCanonicalEmail {
		t.Fatalf("evidence %+v", a.EmailEvidence)
	}
	if linked[1].EmailEvidence.Score != EmailTokenScore {
		t.Fatalf("token evidence %+v", linked[1].EmailEvidence)
	}

	if got := FindEmailLinkedAccounts(current, emailFeatures(t, "marco@gmail.com"), nil); got == nil || len(got) != 0 {
		t.Fatalf("expected empty slice, got %#v", got)
	}
}

func TestMergeLinkedAccounts(t *testing.T) {
	directA := link(accountA, both...)
	indirectB := indirect(directA, accountB, both...)
	emailA := emailLink(t, "marco.rossi@gmail.com", accountA, "marcorossi+x@gmail.com")      // canonical
	emailB := emailLink(t, "marco.rossi@gmail.com", accountB, "marco_rossi@outlook.com")     // handle
	emailC := emailLink(t, "marco.rossi@gmail.com", accountC, "rossi.marco@yahoo.com")       // tokens
	emailD := emailLink(t, "marco.rossi@gmail.com", accountD, "marco.rossi1969@outlook.com") // stem

	merged := MergeLinkedAccounts([]LinkedAccount{directA, indirectB}, []LinkedAccount{emailA, emailB, emailC, emailD, emailC})

	// Each account once: browser accounts first (graph order), then email-only.
	if got := LinkedAccountIDs(merged); !reflect.DeepEqual(got, []uuid.UUID{accountA, accountB, accountC, accountD}) {
		t.Fatalf("merged %v", got)
	}

	// Browser and email evidence on the same account.
	a := merged[0]
	wantSignals := append(append([]Signal{}, both...), emailA.EmailEvidence.Signals...)
	if a.CorrelationType != CorrelationDirect || a.Depth != 1 || !reflect.DeepEqual(a.Path, directA.Path) ||
		!reflect.DeepEqual(a.MatchingSignals, wantSignals) || a.EmailEvidence != emailA.EmailEvidence {
		t.Fatalf("merged direct account %+v", a)
	}
	if !reflect.DeepEqual(a.MatchingSignals[:3], []Signal{SignalDeviceCookieID, SignalLocalStorageID, SignalCanonicalEmail}) {
		t.Fatalf("signal order %v", a.MatchingSignals)
	}

	// The graph path and its evidence are preserved; the email signals are
	// the only ones shared directly with the current account.
	b := merged[1]
	if b.CorrelationType != CorrelationIndirect || b.Depth != 2 || !reflect.DeepEqual(b.Path, indirectB.Path) ||
		!reflect.DeepEqual(b.PathEvidence, indirectB.PathEvidence) || !reflect.DeepEqual(b.MatchingSignals, emailB.EmailEvidence.Signals) {
		t.Fatalf("merged indirect account %+v", b)
	}

	// Email-only accounts have no invented browser relationship.
	if c := merged[2]; c.CorrelationType != CorrelationEmail || len(c.Path) != 0 || c.PathEvidence != nil {
		t.Fatalf("email-only account %+v", c)
	}

	// The inputs are not modified.
	if !reflect.DeepEqual(directA.MatchingSignals, both) || directA.EmailEvidence != nil {
		t.Fatalf("input modified: %+v", directA)
	}
	if got := MergeLinkedAccounts(nil, nil); got == nil || len(got) != 0 {
		t.Fatalf("expected empty slice, got %#v", got)
	}
}

// Browser evidence on one account and email evidence on another stay separate.
func TestMergeDifferentAccounts(t *testing.T) {
	merged := MergeLinkedAccounts([]LinkedAccount{link(accountA, cookieOnly...)},
		[]LinkedAccount{emailLink(t, "marcorossi69@gmail.com", accountB, "marcorossi69@outlook.com")})
	if len(merged) != 2 || merged[0].EmailEvidence != nil || merged[1].CorrelationType != CorrelationEmail {
		t.Fatalf("merged %+v", merged)
	}
}

func TestAssessEmailRedemption(t *testing.T) {
	canonical := emailLink(t, "marco.rossi@gmail.com", accountA, "marcorossi+x@gmail.com")
	handle := emailLink(t, "marcorossi69@gmail.com", accountB, "marcorossi69@outlook.com")
	fuzzy := emailLink(t, "marcorossi@gmail.com", accountC, "marcorossii@outlook.com")
	redeemed := func(ids ...uuid.UUID) []models.Redemption {
		r := []models.Redemption{}
		for _, id := range ids {
			r = append(r, redemption(id, promotion, StatusApproved))
		}
		return r
	}
	// Cookie on A plus canonical email on A: complementary families,
	// combined by the weighted model (99.96), bounded by 100.
	cookieAndEmail := MergeLinkedAccounts([]LinkedAccount{link(accountA, cookieOnly...)}, []LinkedAccount{canonical})
	// Both identifiers on A plus canonical email.
	bothAndEmail := MergeLinkedAccounts([]LinkedAccount{link(accountA, both...)}, []LinkedAccount{canonical})
	// Indirect B through both identifiers (90) with a handle match (75.1):
	// the path gives the score, never their sum.
	indirectAndEmail := MergeLinkedAccounts([]LinkedAccount{link(accountA, both...), indirect(link(accountA, both...), accountB, both...)},
		[]LinkedAccount{handle})
	// Indirect B through single identifiers (72) with the same handle
	// match: the email gives the score.
	weakIndirectAndEmail := MergeLinkedAccounts([]LinkedAccount{link(accountA, cookieOnly...), indirect(link(accountA, cookieOnly...), accountB, cookieOnly...)},
		[]LinkedAccount{handle})

	cases := []struct {
		name       string
		attempt    RedemptionAttempt
		wantScore  int
		wantStatus string
		wantCodes  []string
	}{
		{"canonical match, no prior redemption", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{canonical}}, 0, StatusApproved, []string{}},
		{"canonical match, prior approved redemption", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{canonical}, LinkedRedemptions: redeemed(accountA)},
			CanonicalEmailScore, StatusPendingReview, []string{ReasonEmailLinkedAccountRedemption}},
		{"cross-provider handle, prior approved redemption", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{handle}, LinkedRedemptions: redeemed(accountB)},
			75, StatusApproved, []string{ReasonEmailLinkedAccountRedemption}},
		{"fuzzy, prior approved redemption", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{fuzzy}, LinkedRedemptions: redeemed(accountC)},
			40, StatusApproved, []string{ReasonEmailLinkedAccountRedemption}},
		// Intentional change: complementary browser and email evidence is
		// combined (it was max(80, 95) = 95).
		{"browser and email on the same account: complementary", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: cookieAndEmail, LinkedRedemptions: redeemed(accountA)},
			100, StatusPendingReview, []string{ReasonLinkedAccountPreviousRedemption}},
		{"browser stronger than email", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: bothAndEmail, LinkedRedemptions: redeemed(accountA)},
			100, StatusPendingReview, []string{ReasonLinkedAccountPreviousRedemption}},
		{"indirect path stronger than email evidence", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: indirectAndEmail, LinkedRedemptions: redeemed(accountB)},
			90, StatusPendingReview, []string{ReasonIndirectLinkedAccountRedemption}},
		{"indirect with stronger email evidence", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: weakIndirectAndEmail, LinkedRedemptions: redeemed(accountB)},
			75, StatusApproved, []string{ReasonEmailLinkedAccountRedemption}},
		// Weak email accounts (below the multiplicity threshold) are never
		// summed and add no multiplicity bonus.
		{"weak email accounts never summed", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{handle, fuzzy}, LinkedRedemptions: redeemed(accountB, accountC)},
			75, StatusApproved, []string{ReasonEmailLinkedAccountRedemption, ReasonEmailLinkedAccountRedemption}},
		{"duplicate redemption still denied", RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true,
			LinkedAccounts: []LinkedAccount{canonical}, LinkedRedemptions: redeemed(accountA)},
			CanonicalEmailScore, StatusDenied, []string{ReasonDuplicateRedemption, ReasonEmailLinkedAccountRedemption}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := AssessRedemption(tc.attempt)
			codes := []string{}
			for _, r := range result.Reasons {
				codes = append(codes, r.Code)
			}
			if result.RiskScore != tc.wantScore || result.Status != tc.wantStatus || !reflect.DeepEqual(codes, tc.wantCodes) {
				t.Fatalf("score=%d status=%s reasons=%v", result.RiskScore, result.Status, codes)
			}
			// Linked accounts are recorded even without a redemption.
			if len(result.PotentialLinkedAccounts) != len(tc.attempt.LinkedAccounts) {
				t.Fatalf("linked %+v", result.PotentialLinkedAccounts)
			}
		})
	}

	// The indirect reason with stronger email evidence keeps the graph path
	// and lists only the email signals.
	reason := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: weakIndirectAndEmail,
		LinkedRedemptions: redeemed(accountB)}).Reasons[0]
	if reason.Depth != 2 || len(reason.Path) != 3 || reason.Score != 75 || reason.PathScore != 72 ||
		reason.EmailEvidence == nil || !reflect.DeepEqual(reason.MatchingSignals, handle.EmailEvidence.Signals) {
		t.Fatalf("reason %+v", reason)
	}
	// An indirect account with weaker email evidence keeps the indirect code
	// and claims no shared signal, but still shows the email evidence.
	weak := MergeLinkedAccounts([]LinkedAccount{link(accountA, both...), indirect(link(accountA, both...), accountC, both...)},
		[]LinkedAccount{fuzzy})
	reason = AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: weak,
		LinkedRedemptions: redeemed(accountC)}).Reasons[0]
	if reason.Code != ReasonIndirectLinkedAccountRedemption || reason.Score != 90 ||
		reason.MatchingSignals != nil || reason.EmailEvidence == nil {
		t.Fatalf("reason %+v", reason)
	}
}

func TestEmailLinkedAccountJSON(t *testing.T) {
	linked := emailLink(t, "marcorossi@gmail.com", accountA, "marcorossii@outlook.com")
	result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: []LinkedAccount{linked},
		LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}})

	scoring, err := json.Marshal(result.Scoring)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(withoutBreakdowns(result))
	if err != nil {
		t.Fatal(err)
	}
	// Email score 41 (the email hierarchy, unchanged) gives a correlation of
	// 40 under the weighted model.
	evidence := `{"signals":["email_handle_similarity","email_stem_similarity"],"handleSimilarity":0.909,"stemSimilarity":0.909,` +
		`"score":41,"explanation":"` + fuzzyEmailExplanation + `"}`
	want := `{"riskScore":40,"status":"approved","reasons":[{"code":"email_linked_account_previous_redemption",` +
		`"description":"` + emailFamily.subject + approvedDescription + `","matchedAccountId":"` + accountA.String() + `",` +
		`"matchingSignals":["email_handle_similarity","email_stem_similarity"],"score":40,"emailEvidence":` + evidence + `,` +
		`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":40}],` +
		`"potentialLinkedAccounts":[{"accountId":"` + accountA.String() + `","correlationType":"email","depth":0,` +
		`"matchingSignals":["email_handle_similarity","email_stem_similarity"],"path":[],"emailEvidence":` + evidence + `,"correlationScore":40,` +
		`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":40}],"scoring":` + string(scoring) + `}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
