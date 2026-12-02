package detection

import (
	"math"
	"testing"

	"argus_be/src/database/models"
)

// withEmail returns a direct account with the given browser signals and, if
// emailScore > 0, email evidence of that score.
func withEmail(emailScore int, signals ...Signal) LinkedAccount {
	account := link(accountA, signals...)
	if emailScore > 0 {
		account.EmailEvidence = &EmailEvidence{Score: emailScore}
	}
	return account
}

// directScore is the pairwise correlation score of an account.
func directScore(account LinkedAccount) float64 {
	return correlate(account).DirectScore
}

func TestSigmoid(t *testing.T) {
	if sigmoid(0) != 0.5 || math.Abs(sigmoid(3)+sigmoid(-3)-1) > 1e-12 {
		t.Fatal("sigmoid is not centered and symmetric")
	}
	for _, z := range []float64{-1000, -10, -1, 0, 1, 10, 1000} {
		if s := sigmoid(z); s < 0 || s > 1 || math.IsNaN(s) {
			t.Fatalf("sigmoid(%v) = %v", z, s)
		}
	}
}

// Dependent signals are grouped inside their family first.
func TestFamilyFeatures(t *testing.T) {
	cases := []struct {
		name    string
		account LinkedAccount
		family  Family
		want    float64
	}{
		{"no identifier", withEmail(0), FamilyPersistent, 0},
		{"cookie only", withEmail(0, SignalDeviceCookieID), FamilyPersistent, SinglePersistentFeature},
		{"local storage only", withEmail(0, SignalLocalStorageID), FamilyPersistent, SinglePersistentFeature},
		{"both identifiers", withEmail(0, both...), FamilyPersistent, 1},
		{"visitor ID only", withEmail(0, SignalFingerprintID), FamilyDevice, VisitorOnlyFeature},
		{"device hash only", withEmail(0, SignalDeviceHash), FamilyDevice, HashOnlyFeature},
		{"visitor ID and device hash", withEmail(0, SignalFingerprintID, SignalDeviceHash), FamilyDevice, 1},
		{"canonical email", withEmail(CanonicalEmailScore), FamilyEmail, 1},
		{"handle", withEmail(EmailHandleScore), FamilyEmail, float64(EmailHandleScore) / CanonicalEmailScore},
		{"IP only", withEmail(0, SignalIPAddress), FamilyNetwork, NetworkSignalFeature},
		{"IP and headers", withEmail(0, SignalIPAddress, SignalHTTPHeaders), FamilyNetwork, 1},
		{"address", withEmail(0, SignalShippingAddress), FamilyAddress, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			features := familyFeatures(tc.account)
			if features[tc.family] != tc.want {
				t.Fatalf("%s = %v, want %v", tc.family, features[tc.family], tc.want)
			}
			for family, value := range features {
				if value < 0 || value > 1 {
					t.Fatalf("%s = %v outside [0, 1]", family, value)
				}
			}
		})
	}
}

// The documented pairwise scores (detection.md), rounded only for the check.
func TestWeightedAggregation(t *testing.T) {
	fingerprint := []Signal{SignalFingerprintID, SignalDeviceHash}
	cases := []struct {
		name    string
		account LinkedAccount
		want    int
	}{
		{"both identifiers", withEmail(0, both...), 97},
		{"one identifier", withEmail(0, SignalDeviceCookieID), 87},
		{"canonical email", withEmail(CanonicalEmailScore), 95},
		{"email handle", withEmail(EmailHandleScore), 75},
		{"email stem + numbers", withEmail(EmailStemNumericScore), 69},
		{"email tokens", withEmail(EmailTokenScore), 54},
		{"email stem", withEmail(EmailStemScore), 46},
		{"weakest fuzzy email", withEmail(FuzzyEmailMinScore), 25},
		{"visitor ID + device hash", withEmail(0, fingerprint...), 62},
		{"visitor ID only", withEmail(0, SignalFingerprintID), 45},
		{"device hash only", withEmail(0, SignalDeviceHash), 17},
		{"fingerprint + headers (fresh profile, same machine)", withEmail(0, SignalFingerprintID, SignalDeviceHash, SignalHTTPHeaders), 67},
		{"fingerprint + IP + headers", withEmail(0, SignalFingerprintID, SignalDeviceHash, SignalIPAddress, SignalHTTPHeaders), 71},
		{"address", withEmail(0, SignalShippingAddress), 40},
		{"address + IP + headers", withEmail(0, SignalShippingAddress, SignalIPAddress, SignalHTTPHeaders), 50},
		{"email handle + headers", withEmail(EmailHandleScore, SignalHTTPHeaders), 79},
		{"same browser: everything", withEmail(0, SignalDeviceCookieID, SignalLocalStorageID, SignalFingerprintID, SignalDeviceHash, SignalHTTPHeaders), 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := correlate(tc.account)
			if got := roundScore(b.DirectScore); got != tc.want {
				t.Fatalf("score %d (%.3f), want %d", got, b.DirectScore, tc.want)
			}
			// z is the bias plus the reported contributions.
			z := b.Bias
			for _, term := range b.Families {
				if term.Contribution != term.Feature*term.Weight {
					t.Fatalf("contribution %+v", term)
				}
				z += term.Contribution
			}
			if math.Abs(z-b.Z) > 1e-12 || math.Abs(b.DirectScore-100*sigmoid(b.Z)) > 1e-9 {
				t.Fatalf("breakdown %+v", b)
			}
			if b.Policy != ScoringPolicyVersion || len(b.Families) != len(families) || b.Selected != SelectedDirect || b.Score != b.DirectScore {
				t.Fatalf("breakdown %+v", b)
			}
		})
	}
}

// The review policy implied by the weights.
func TestModelThresholds(t *testing.T) {
	above := []LinkedAccount{withEmail(0, both...), withEmail(0, SignalLocalStorageID), withEmail(CanonicalEmailScore)}
	below := []LinkedAccount{
		withEmail(0, SignalFingerprintID, SignalDeviceHash, SignalIPAddress, SignalHTTPHeaders),
		withEmail(0, SignalShippingAddress, SignalIPAddress, SignalHTTPHeaders),
		withEmail(EmailTokenScore, SignalIPAddress, SignalHTTPHeaders),
		withEmail(EmailHandleScore, SignalHTTPHeaders),
	}
	for _, account := range above {
		if s := directScore(account); s < ReviewThreshold {
			t.Errorf("%v: %.1f below the review threshold", account.MatchingSignals, s)
		}
	}
	for _, account := range below {
		if s := directScore(account); s >= ReviewThreshold {
			t.Errorf("%v: %.1f reaches the review threshold", account.MatchingSignals, s)
		}
	}
}

// Missing evidence never creates a correlation; network evidence alone
// never establishes one.
func TestMissingAndNetworkOnlyEvidence(t *testing.T) {
	for _, account := range []LinkedAccount{
		withEmail(0),
		withEmail(0, SignalIPAddress),
		withEmail(0, SignalHTTPHeaders),
		withEmail(0, SignalIPAddress, SignalHTTPHeaders),
		{AccountID: accountB, CorrelationType: CorrelationIndirect}, // no path evidence
	} {
		if b := correlate(account); b.Score != 0 || b.DirectScore != 0 || b.IndirectScore != 0 {
			t.Fatalf("%v: %+v", account.MatchingSignals, b)
		}
	}

	// Network-only accounts are not linked in the first place, and add no
	// risk even when they redeemed.
	str := func(s string) *string { return &s }
	network := models.Observation{AccountID: accountA, IPAddress: str("1.2.3.4"), UserAgent: str("Chrome"), AcceptLanguage: str("it")}
	currentObs := network
	currentObs.AccountID = current
	if linked := FindLinkedAccounts(currentObs, []models.Observation{network}); len(linked) != 0 {
		t.Fatalf("network-only link %+v", linked)
	}
	result := AssessRedemption(RedemptionAttempt{PromotionID: promotion,
		LinkedAccounts:    []LinkedAccount{withEmail(0, SignalIPAddress, SignalHTTPHeaders)},
		LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}})
	if result.RiskScore != 0 || result.Status != StatusApproved {
		t.Fatalf("network-only risk %+v", result)
	}
}

// All signal combinations and email levels: scores stay in [0, 100], and
// adding any signal (or stronger email evidence) never lowers them.
func TestBoundednessAndMonotonicity(t *testing.T) {
	browser := []Signal{SignalDeviceCookieID, SignalLocalStorageID, SignalFingerprintID, SignalDeviceHash,
		SignalShippingAddress, SignalIPAddress, SignalHTTPHeaders}
	emailLevels := []int{0, FuzzyEmailMinScore, EmailStemScore, EmailTokenScore, EmailStemNumericScore, EmailHandleScore, CanonicalEmailScore}

	signalsOf := func(mask int) []Signal {
		signals := []Signal{}
		for i, s := range browser {
			if mask&(1<<i) != 0 {
				signals = append(signals, s)
			}
		}
		return signals
	}
	for mask := 0; mask < 1<<len(browser); mask++ {
		for e, level := range emailLevels {
			score := directScore(withEmail(level, signalsOf(mask)...))
			if score < 0 || score > MaxScore || math.IsNaN(score) {
				t.Fatalf("%v email %d: %v", signalsOf(mask), level, score)
			}
			for i := range browser {
				if more := directScore(withEmail(level, signalsOf(mask|1<<i)...)); more < score {
					t.Fatalf("adding %s lowered %v: %v -> %v", browser[i], signalsOf(mask), score, more)
				}
			}
			if e+1 < len(emailLevels) {
				if more := directScore(withEmail(emailLevels[e+1], signalsOf(mask)...)); more < score {
					t.Fatalf("stronger email lowered %v: %v -> %v", signalsOf(mask), score, more)
				}
			}
		}
	}
}

// Visitor ID and device hash overlap: both score more than either, but less
// than if they were independent families.
func TestFingerprintDoubleCounting(t *testing.T) {
	visitor := directScore(withEmail(0, SignalFingerprintID))
	hash := directScore(withEmail(0, SignalDeviceHash))
	both := directScore(withEmail(0, SignalFingerprintID, SignalDeviceHash))
	independent := 100 * sigmoid(ModelBias+DeviceWeight*(VisitorOnlyFeature+HashOnlyFeature))
	if !(both > visitor && visitor > hash && both < independent) {
		t.Fatalf("visitor %.1f hash %.1f both %.1f independent %.1f", visitor, hash, both, independent)
	}
	// The old additive weights gave 90 with the headers: now 67, below review.
	if s := directScore(withEmail(0, SignalFingerprintID, SignalDeviceHash, SignalHTTPHeaders)); s >= ReviewThreshold {
		t.Fatalf("fingerprint + headers %.1f", s)
	}
}

// Complementary medium-strength families score more than either alone.
func TestComplementaryEvidence(t *testing.T) {
	fingerprint := []Signal{SignalFingerprintID, SignalDeviceHash}
	handle := directScore(withEmail(EmailHandleScore))
	device := directScore(withEmail(0, fingerprint...))
	combined := directScore(withEmail(EmailHandleScore, fingerprint...))
	if combined <= max(handle, device) || combined < ReviewThreshold || combined > MaxScore {
		t.Fatalf("handle %.1f device %.1f combined %.1f", handle, device, combined)
	}
	// The email feature uses only the strongest email evidence: the other
	// signals of the same address are never accumulated.
	account := withEmail(EmailHandleScore)
	account.MatchingSignals = []Signal{SignalEmailHandle, SignalEmailStem, SignalEmailToken, SignalEmailNumeric}
	if got := directScore(account); got != handle {
		t.Fatalf("email signals accumulated: %.3f vs %.3f", got, handle)
	}
}

// Indirect accounts keep the stronger of their direct evidence and path
// score, never their sum.
func TestIndirectSelection(t *testing.T) {
	path := indirect(link(accountA, both...), accountB, both...) // 90
	b := correlate(path)
	if b.Selected != SelectedIndirect || b.Score != 90 || b.DirectScore != 0 || b.IndirectScore != 90 {
		t.Fatalf("path only %+v", b)
	}
	path.EmailEvidence = &EmailEvidence{Score: EmailHandleScore} // 75.1 < 90
	if b := correlate(path); b.Selected != SelectedIndirect || b.Score != 90 || b.DirectScore < 75 {
		t.Fatalf("weaker email %+v", b)
	}
	path.EmailEvidence = &EmailEvidence{Score: CanonicalEmailScore} // 95.3 > 90
	if b := correlate(path); b.Selected != SelectedDirect || b.Score != b.DirectScore || b.Score > 96 {
		t.Fatalf("stronger email %+v", b)
	}
}

// redeemedAccounts returns n canonical email accounts with an approved
// redemption, and their redemptions.
func redeemedAccounts(n int, status string) ([]LinkedAccount, []models.Redemption) {
	linked, redemptions := []LinkedAccount{}, []models.Redemption{}
	for i := range n {
		account := withEmail(CanonicalEmailScore)
		account.AccountID, account.CorrelationType = id(1000+i), CorrelationEmail
		linked = append(linked, account)
		redemptions = append(redemptions, redemption(account.AccountID, promotion, status))
	}
	return linked, redemptions
}

// One, three and ten equivalent accounts: risk never decreases, the bonus
// has diminishing returns and is capped.
func TestMultiplicity(t *testing.T) {
	assess := func(n int, status string) Result {
		linked, redemptions := redeemedAccounts(n, status)
		return AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked, LinkedRedemptions: redemptions})
	}

	one, three, ten := assess(1, StatusApproved), assess(3, StatusApproved), assess(10, StatusApproved)
	if one.RiskScore != 95 || one.Scoring.MultiplicityBonus != 0 || one.Scoring.QualifyingAccounts != 0 {
		t.Fatalf("one %+v", one.Scoring)
	}
	// 95.3 + 5 * log2(1 + 2 * 0.953) = 95.3 + 7.7, capped at 100.
	if three.RiskScore != 100 || three.Scoring.QualifyingAccounts != 2 || math.Abs(three.Scoring.MultiplicityBonus-7.70) > 0.01 {
		t.Fatalf("three %+v", three.Scoring)
	}
	if ten.RiskScore != 100 || ten.Scoring.QualifyingAccounts != 9 || ten.Scoring.MultiplicityBonus != MaxMultiplicityBonus {
		t.Fatalf("ten %+v", ten.Scoring)
	}
	if one.Status != StatusPendingReview || ten.Status != StatusPendingReview || len(three.Reasons) != 4 ||
		three.Reasons[3].Code != ReasonMultipleLinkedAccounts || three.Reasons[3].Scoring == nil {
		t.Fatalf("reasons %+v", three.Reasons)
	}

	// Pending reviews do not saturate as fast: non-decreasing and visible.
	previous, previousBonus := 0.0, -1.0
	for n := 1; n <= 12; n++ {
		s := assess(n, StatusPendingReview).Scoring
		if s.FinalRisk < previous || s.MultiplicityBonus < previousBonus || s.MultiplicityBonus > MaxMultiplicityBonus || s.FinalRisk > MaxScore {
			t.Fatalf("n=%d %+v", n, s)
		}
		if s.FinalRisk != min(MaxScore, s.BaseRisk+s.MultiplicityBonus) {
			t.Fatalf("n=%d final %+v", n, s)
		}
		previous, previousBonus = s.FinalRisk, s.MultiplicityBonus
	}
}

func TestMultiplicityBonus(t *testing.T) {
	if multiplicityBonus(0) != 0 || multiplicityBonus(1) != MultiplicityAlpha || multiplicityBonus(1000) != MaxMultiplicityBonus {
		t.Fatal("bonus endpoints")
	}
	// Diminishing returns: each additional unit adds less than the previous.
	gain := math.Inf(1)
	for n := 0.0; n < 6; n++ {
		next := multiplicityBonus(n+1) - multiplicityBonus(n)
		if next < 0 || next > gain {
			t.Fatalf("gain at %v: %v after %v", n, next, gain)
		}
		gain = next
	}
}

// Only distinct accounts with a relevant redemption and a strong enough
// correlation count; the base account is excluded.
func TestMultiplicityEligibility(t *testing.T) {
	strong, redemptions := redeemedAccounts(1, StatusApproved)
	weak := []LinkedAccount{
		withEmail(0, SignalFingerprintID, SignalDeviceHash, SignalIPAddress, SignalHTTPHeaders), // 71: device cluster
		withEmail(0, SignalShippingAddress),                                                     // 40: household
	}
	weak[0].AccountID, weak[1].AccountID = accountB, accountC
	unredeemed := withEmail(CanonicalEmailScore)
	unredeemed.AccountID = accountD
	denied := withEmail(CanonicalEmailScore)
	denied.AccountID = accountE

	attempt := RedemptionAttempt{PromotionID: promotion,
		// The strong account is listed twice: it counts once.
		LinkedAccounts: []LinkedAccount{strong[0], weak[0], weak[1], unredeemed, denied, strong[0]},
		LinkedRedemptions: append(redemptions,
			redemption(accountB, promotion, StatusApproved), redemption(accountC, promotion, StatusApproved),
			redemption(accountE, promotion, StatusDenied), redemption(strong[0].AccountID, promotion, StatusApproved)),
	}
	result := AssessRedemption(attempt)
	s := result.Scoring
	if s.QualifyingAccounts != 0 || s.EffectiveCount != 0 || s.MultiplicityBonus != 0 || *s.BaseAccountID != strong[0].AccountID {
		t.Fatalf("scoring %+v", s)
	}
	if result.RiskScore != 95 || len(result.PotentialLinkedAccounts) != 5 {
		t.Fatalf("risk %d linked %d", result.RiskScore, len(result.PotentialLinkedAccounts))
	}

	// Without any relevant redemption: zero, whatever the correlations.
	attempt.LinkedRedemptions = nil
	if s := AssessRedemption(attempt).Scoring; s.BaseRisk != 0 || s.FinalRisk != 0 || s.BaseAccountID != nil {
		t.Fatalf("no history %+v", s)
	}
}

// Weighted by correlation and status: a pending account counts 0.9 of an
// approved one.
func TestMultiplicityStatusWeighting(t *testing.T) {
	linked, approved := redeemedAccounts(2, StatusApproved)
	_, pending := redeemedAccounts(2, StatusPendingReview)
	mixed := []models.Redemption{approved[0], pending[1]}

	a := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked, LinkedRedemptions: approved}).Scoring
	m := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked, LinkedRedemptions: mixed}).Scoring
	if math.Abs(m.EffectiveCount-0.9*a.EffectiveCount) > 1e-12 || m.BaseRisk != a.BaseRisk || *m.BaseAccountID != linked[0].AccountID {
		t.Fatalf("approved %+v mixed %+v", a, m)
	}
}

// A duplicate redemption is denied whatever the score.
func TestDuplicateRedemptionDenied(t *testing.T) {
	linked, redemptions := redeemedAccounts(10, StatusApproved)
	for _, attempt := range []RedemptionAttempt{
		{PromotionID: promotion, AlreadyRedeemed: true},
		{PromotionID: promotion, AlreadyRedeemed: true, LinkedAccounts: linked, LinkedRedemptions: redemptions},
	} {
		result := AssessRedemption(attempt)
		if result.Status != StatusDenied || result.Reasons[0].Code != ReasonDuplicateRedemption {
			t.Fatalf("%+v", result)
		}
	}
}
