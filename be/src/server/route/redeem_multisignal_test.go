package route

import (
	"testing"

	"argus_be/src/database"
	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/detection"
	"argus_be/src/server/handler/service"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// browserProfile is a synthetic browser: its persistent identifiers.
type browserProfile struct{ device, local uuid.UUID }

func newProfile() browserProfile { return browserProfile{uuid.New(), uuid.New()} }

// signupIn records the account's signup from the browser.
func signupIn(t *testing.T, db *gorm.DB, account models.Account, p browserProfile) {
	t.Helper()
	testdb.Observation(t, db, account.ID, "signup", &p.device, &p.local)
}

// redeemIn redeems the code as the account from the browser and returns the
// status and detection details.
func redeemIn(t *testing.T, account models.Account, p browserProfile, code string) (string, service.DetectionDetails) {
	t.Helper()
	newApp(t) // loads the configuration (JWT secret) before signing the session
	return redeemDetails(t, newClient(t, account.ID, p.device, p.local), code)
}

// findLinked returns the stored linked account with the given ID.
func findLinked(linked []detection.LinkedAccount, id uuid.UUID) *detection.LinkedAccount {
	for i := range linked {
		if linked[i].AccountID == id {
			return &linked[i]
		}
	}
	return nil
}

// reasonFor returns the stored reason about the given account.
func reasonFor(reasons []detection.Reason, id uuid.UUID) *detection.Reason {
	for i := range reasons {
		if reasons[i].MatchedAccountID != nil && *reasons[i].MatchedAccountID == id {
			return &reasons[i]
		}
	}
	return nil
}

// gmailPair returns two addresses with the same Gmail canonical email.
func gmailPair() (string, string) {
	stem := letters(10)
	return stem[:4] + "." + stem[4:] + "@gmail.com", stem + "+c@gmail.com"
}

// The scenario discovered manually: A redeemed; B, from A's browser, is sent
// to review; C, from an isolated browser, has B's canonical email.
func TestRedeemMixedSignalScenario(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	p1, p3 := newProfile(), newProfile()
	emailB, emailC := gmailPair()
	a := emailAccount(t, db, letters(10)+"@outlook.com")
	b := emailAccount(t, db, emailB)
	c := emailAccount(t, db, emailC)

	signupIn(t, db, a, p1)
	if status, _ := redeemIn(t, a, p1, promotion.Code); status != "approved" {
		t.Fatalf("A: %s", status)
	}
	signupIn(t, db, b, p1)
	if status, d := redeemIn(t, b, p1, promotion.Code); status != "pending_review" || d.RiskScore != 97 {
		t.Fatalf("B: %s %d", status, d.RiskScore)
	}
	signupIn(t, db, c, p3)
	status, details := redeemIn(t, c, p3, promotion.Code)

	r := storedRedemptions(t, db, c.ID)[0]
	// B gives the base risk (0.9 * 95.3 = 85.7); A (85.5) adds a
	// multiplicity bonus of 5 * log2(1 + 0.855) = 4.5: 90.2 (intentional
	// change: it was max(85.7, 85.5) = 86).
	if status != "pending_review" || r.Status != "pending_review" || r.RiskScore != 90 || details.RiskScore != 90 ||
		details.Scoring.QualifyingAccounts != 1 || *details.Scoring.BaseAccountID != b.ID {
		t.Fatalf("C: status=%s stored=%s score=%d scoring %+v", status, r.Status, r.RiskScore, details.Scoring)
	}
	// C -> B costs no email query (B has C's canonical email, already known).
	if e := details.Exploration; e.Queries != 3 || e.CanonicalEmailLookups != 0 || e.Truncated {
		t.Fatalf("exploration %+v", e)
	}

	reasons, linked := decodeAssessment(t, r)
	lb, la := findLinked(linked, b.ID), findLinked(linked, a.ID)
	if len(linked) != 2 || lb == nil || la == nil {
		t.Fatalf("linked %s", r.PotentialLinkedAccounts)
	}
	// B: direct canonical email edge; previous attempt pending review.
	if lb.CorrelationType != detection.CorrelationEmail || lb.Depth != 1 || !equalJSON(t, lb.Path, []uuid.UUID{c.ID, b.ID}) ||
		lb.CorrelationScore != 95 || lb.PreviousRedemptionStatus != detection.StatusPendingReview || lb.StatusWeight != 0.9 || lb.RiskContribution != 86 {
		t.Fatalf("B %+v", lb)
	}
	// A: indirect through the mixed-signal path C -email-> B -browser-> A.
	wantSteps := []detection.PathStep{
		{FromAccountID: c.ID, ToAccountID: b.ID, MatchingSignals: []detection.Signal{detection.SignalCanonicalEmail}, Score: 95},
		{FromAccountID: b.ID, ToAccountID: a.ID, MatchingSignals: []detection.Signal{detection.SignalDeviceCookieID, detection.SignalLocalStorageID}, Score: 100},
	}
	if la.CorrelationType != detection.CorrelationIndirect || la.Depth != 2 || len(la.MatchingSignals) != 0 ||
		!equalJSON(t, la.PathEvidence, wantSteps) || la.PathScore != 86 || la.CorrelationScore != 86 ||
		la.PreviousRedemptionStatus != detection.StatusApproved || la.StatusWeight != 1 || la.RiskContribution != 86 {
		t.Fatalf("A %+v", la)
	}

	// Both reasons are persisted with their evidence.
	rb, ra := reasonFor(reasons, b.ID), reasonFor(reasons, a.ID)
	if len(reasons) != 3 || rb == nil || ra == nil || reasons[2].Code != detection.ReasonMultipleLinkedAccounts || reasons[2].Scoring == nil {
		t.Fatalf("reasons %s", r.Reasons)
	}
	if rb.Code != detection.ReasonEmailLinkedAccountPendingReview || rb.Score != 95 || rb.RiskContribution != 86 ||
		rb.PreviousRedemptionStatus != detection.StatusPendingReview || rb.EmailEvidence == nil {
		t.Fatalf("B reason %+v", rb)
	}
	if ra.Code != detection.ReasonMixedSignalLinkedAccountRedemption || ra.MatchingSignals != nil || !equalJSON(t, ra.PathEvidence, wantSteps) ||
		ra.PathScore != 86 || ra.RiskContribution != 86 || ra.PreviousRedemptionStatus != detection.StatusApproved {
		t.Fatalf("A reason %+v", ra)
	}
}

// Opposite direction: C shares a browser with B; B has A's canonical email.
func TestRedeemMixedSignalOppositeDirection(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	p1, p2 := newProfile(), newProfile()
	emailA, emailB := gmailPair()
	a, b, c := emailAccount(t, db, emailA), emailAccount(t, db, emailB), emailAccount(t, db, letters(10)+"@outlook.com")

	signupIn(t, db, a, p1)
	redeemIn(t, a, p1, promotion.Code)
	signupIn(t, db, b, p2)
	signupIn(t, db, c, p2)
	status, details := redeemIn(t, c, p2, promotion.Code)

	r := storedRedemptions(t, db, c.ID)[0]
	reasons, linked := decodeAssessment(t, r)
	la := findLinked(linked, a.ID)
	if status != "pending_review" || r.RiskScore != 86 || la == nil || la.Depth != 2 ||
		la.PathEvidence[0].Score != 100 || la.PathEvidence[1].MatchingSignals[0] != detection.SignalCanonicalEmail {
		t.Fatalf("status=%s score=%d linked=%s", status, r.RiskScore, r.PotentialLinkedAccounts)
	}
	if len(reasons) != 1 || reasons[0].Code != detection.ReasonMixedSignalLinkedAccountRedemption {
		t.Fatalf("reasons %s", r.Reasons)
	}
	if e := details.Exploration; e.CanonicalEmailLookups != 1 || e.Queries > detection.MaxGraphQueries {
		t.Fatalf("exploration %+v", e)
	}
}

// Repeated suspicious attempts by B never accumulate: C's risk stays 90 (as
// with a single attempt) and B gives one reason.
func TestRedeemRepeatedPendingAttempts(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	p1, p3 := newProfile(), newProfile()
	emailB, emailC := gmailPair()
	a, b, c := emailAccount(t, db, letters(10)+"@outlook.com"), emailAccount(t, db, emailB), emailAccount(t, db, emailC)

	signupIn(t, db, a, p1)
	redeemIn(t, a, p1, promotion.Code)
	signupIn(t, db, b, p1)
	for i := range 3 {
		// Never denied: B has no approved redemption; never above 97.
		if status, d := redeemIn(t, b, p1, promotion.Code); status != "pending_review" || d.RiskScore != 97 {
			t.Fatalf("B attempt %d: %s %d", i+1, status, d.RiskScore)
		}
	}
	signupIn(t, db, c, p3)
	status, details := redeemIn(t, c, p3, promotion.Code)
	r := storedRedemptions(t, db, c.ID)[0]
	reasons, _ := decodeAssessment(t, r)
	bReasons := 0
	for _, reason := range reasons {
		if reason.MatchedAccountID != nil && *reason.MatchedAccountID == b.ID {
			bReasons++
		}
	}
	if status != "pending_review" || details.RiskScore != 90 || r.RiskScore != 90 || bReasons != 1 || len(reasons) != 3 {
		t.Fatalf("C: %s %d, %d reasons for B: %s", status, r.RiskScore, bReasons, r.Reasons)
	}
}

// A fuzzy email match is pairwise evidence only: it never leads to B's
// browser neighbors.
func TestRedeemFuzzyEmailIsNotAGraphEdge(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	p1, p3 := newProfile(), newProfile()
	stem := letters(10)
	a, b, c := emailAccount(t, db, letters(10)+"@outlook.com"), emailAccount(t, db, stem+"@gmail.com"), emailAccount(t, db, stem+"x@outlook.com")

	signupIn(t, db, a, p1)
	redeemIn(t, a, p1, promotion.Code)
	signupIn(t, db, b, p1)
	if status, _ := redeemIn(t, b, p1, promotion.Code); status != "pending_review" {
		t.Fatalf("B: %s", status)
	}
	signupIn(t, db, c, p3)
	status, details := redeemIn(t, c, p3, promotion.Code)

	r := storedRedemptions(t, db, c.ID)[0]
	_, linked := decodeAssessment(t, r)
	lb := findLinked(linked, b.ID)
	if findLinked(linked, a.ID) != nil || lb == nil || lb.Depth != 0 || len(lb.Path) != 0 || lb.EmailEvidence == nil ||
		lb.EmailEvidence.Score >= detection.CanonicalEmailScore {
		t.Fatalf("linked %s", r.PotentialLinkedAccounts)
	}
	// B's pending review still weighs on its own (weak) email evidence,
	// below the review threshold.
	if status != "approved" || r.RiskScore != lb.RiskContribution || lb.RiskContribution == 0 || r.RiskScore >= detection.ReviewThreshold ||
		lb.PreviousRedemptionStatus != detection.StatusPendingReview || details.Exploration.Queries != 0 {
		t.Fatalf("status=%s score=%d linked %+v exploration %+v", status, r.RiskScore, lb, details.Exploration)
	}
}

// A strong canonical match whose only relevant redemption is a pending
// review: the approved account behind it is three hops away, beyond the
// maximum depth. And the same match without any previous redemption.
func TestRedeemCanonicalMatchPendingOnly(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	p1, p2, p3 := newProfile(), newProfile(), newProfile()
	emailX, emailY := gmailPair()
	emailB, emailC := gmailPair()
	x, y := emailAccount(t, db, emailX), emailAccount(t, db, emailY)
	b, c := emailAccount(t, db, emailB), emailAccount(t, db, emailC)

	signupIn(t, db, x, p1)
	redeemIn(t, x, p1, promotion.Code) // approved
	signupIn(t, db, y, p2)             // Y: X's canonical email, never redeems
	signupIn(t, db, b, p2)             // B: Y's browser
	if status, d := redeemIn(t, b, p2, promotion.Code); status != "pending_review" || d.RiskScore != 86 {
		t.Fatalf("B: %s %d (B -browser-> Y -email-> X)", status, d.RiskScore)
	}

	signupIn(t, db, c, p3)
	status, details := redeemIn(t, c, p3, promotion.Code)
	r := storedRedemptions(t, db, c.ID)[0]
	reasons, linked := decodeAssessment(t, r)
	if status != "pending_review" || r.RiskScore != 86 || findLinked(linked, x.ID) != nil || findLinked(linked, y.ID) == nil ||
		len(reasons) != 1 || reasons[0].Code != detection.ReasonEmailLinkedAccountPendingReview || details.RiskScore != 86 {
		t.Fatalf("C: %s %d linked=%s reasons=%s", status, r.RiskScore, r.PotentialLinkedAccounts, r.Reasons)
	}

	// Without any previous redemption: correlated, no risk.
	emailD, emailE := gmailPair()
	d, e := emailAccount(t, db, emailD), emailAccount(t, db, emailE)
	signupIn(t, db, d, newProfile())
	pe := newProfile()
	signupIn(t, db, e, pe)
	status, details = redeemIn(t, e, pe, promotion.Code)
	if status != "approved" || details.RiskScore != 0 || len(details.PotentialLinkedAccounts) != 1 ||
		details.PotentialLinkedAccounts[0].PreviousRedemptionStatus != detection.StatusNone || details.PotentialLinkedAccounts[0].CorrelationScore != 95 {
		t.Fatalf("E: %s %+v", status, details)
	}
}

// Unrelated accounts: nothing linked, risk 0.
func TestRedeemUnrelatedAccounts(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	a, b := emailAccount(t, db, letters(10)+"@gmail.com"), emailAccount(t, db, letters(10)+"@outlook.com")
	pa, pb := newProfile(), newProfile()
	signupIn(t, db, a, pa)
	redeemIn(t, a, pa, promotion.Code)
	signupIn(t, db, b, pb)
	status, details := redeemIn(t, b, pb, promotion.Code)
	if status != "approved" || details.RiskScore != 0 || len(details.PotentialLinkedAccounts) != 0 || len(details.Reasons) != 0 {
		t.Fatalf("B: %s %+v", status, details)
	}
}
