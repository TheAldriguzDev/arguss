package detection

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Email addresses of the multi-signal tests. The current account's address
// and canonicalB are the same mailbox once Gmail dots and "+" are removed.
const (
	currentAddress = "marco.rossi@gmail.com"
	canonicalB     = "marcorossi+b@gmail.com"
	currentCanon   = "marcorossi@gmail.com"
	otherCanon     = "lucabruni@gmail.com"
	similarCanon   = "lucabruni1@gmail.com"
)

// emailStore adds an in-memory account_email_features table to store, with
// the canonical email lookups. emailErr fails only the email lookups.
type emailStore struct {
	store
	emails   []models.AccountEmailFeature
	emailErr error
}

// feature is a stored canonical email of an account.
func feature(accountID uuid.UUID, canonical string) models.AccountEmailFeature {
	return models.AccountEmailFeature{AccountID: accountID, CanonicalEmail: canonical}
}

// lookup returns the GraphLookup with both signal families enabled.
func (s *emailStore) lookup() GraphLookup {
	l := s.store.lookup()
	l.EmailsByAccounts = func(accountIDs []uuid.UUID) ([]models.AccountEmailFeature, error) {
		s.queries++
		return s.filterEmails(func(f models.AccountEmailFeature) bool { return slices.Contains(accountIDs, f.AccountID) }), s.emailErr
	}
	l.AccountsByEmails = func(emails []string) ([]models.AccountEmailFeature, error) {
		s.queries++
		return s.filterEmails(func(f models.AccountEmailFeature) bool { return slices.Contains(emails, f.CanonicalEmail) }), s.emailErr
	}
	return l
}

// filterEmails returns the stored features satisfying keep.
func (s *emailStore) filterEmails(keep func(models.AccountEmailFeature) bool) []models.AccountEmailFeature {
	found := []models.AccountEmailFeature{}
	for _, f := range s.emails {
		if keep(f) {
			found = append(found, f)
		}
	}
	return found
}

// canonicalSeed links the given accounts to the current one by exact
// canonical email, as FindEmailLinkedAccounts does.
func canonicalSeed(t *testing.T, ids ...uuid.UUID) EmailSeed {
	t.Helper()
	seed := EmailSeed{CanonicalEmail: currentCanon, Linked: []LinkedAccount{}}
	for _, id := range ids {
		seed.Linked = append(seed.Linked, emailLink(t, currentAddress, id, canonicalB))
	}
	return seed
}

// emailNode is the expected first-level account linked by canonical email,
// before MergeLinkedAccounts adds its signals and evidence.
func emailNode(accountID uuid.UUID) LinkedAccount {
	return LinkedAccount{
		AccountID:       accountID,
		CorrelationType: CorrelationEmail,
		Depth:           1,
		MatchingSignals: []Signal{},
		Path:            []uuid.UUID{current, accountID},
	}
}

func TestExploreMultiSignalGraph(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	small := func(change func(*limits)) limits { l := defaultLimits; change(&l); return l }
	eB, eD := emailNode(accountB), emailNode(accountD)
	directB := link(accountB, both...)
	canonical := []Signal{SignalCanonicalEmail}

	// B is both a direct browser account and a canonical email match: its
	// first step carries both families.
	bothFamiliesB := directB
	bothFamiliesA := LinkedAccount{
		AccountID: accountA, CorrelationType: CorrelationIndirect, Depth: 2, MatchingSignals: []Signal{},
		Path: []uuid.UUID{current, accountB, accountA},
		PathEvidence: []PathStep{
			{current, accountB, []Signal{SignalDeviceCookieID, SignalLocalStorageID, SignalCanonicalEmail}, 100},
			{accountB, accountA, cookieOnly, 80},
		},
		PathScore: 72,
	}

	cases := []struct {
		name         string
		observations []models.Observation
		emails       []models.AccountEmailFeature
		seed         EmailSeed
		limits       limits
		want         []LinkedAccount
		wantStats    Exploration
	}{
		{"canonical email to browser: C -email-> B -browser-> A", []models.Observation{
			obs(accountB, "signup", new(c1), new(l1)),
			obs(accountA, "signup", new(c1), new(l1)),
		}, []models.AccountEmailFeature{feature(current, currentCanon), feature(accountB, currentCanon), feature(accountA, otherCanon)},
			canonicalSeed(t, accountB), defaultLimits,
			[]LinkedAccount{eB, indirect(eB, accountA, both...)},
			Exploration{Queries: 3, IdentifierLookups: 2}},
		{"browser to canonical email: C -browser-> B -email-> A", []models.Observation{
			obs(accountB, "signup", new(c2), new(l2)),
		}, []models.AccountEmailFeature{feature(current, currentCanon), feature(accountB, otherCanon), feature(accountA, otherCanon)},
			EmailSeed{CanonicalEmail: currentCanon}, defaultLimits,
			[]LinkedAccount{directB, indirect(directB, accountA, canonical...)},
			Exploration{Queries: 3, IdentifierLookups: 1, CanonicalEmailLookups: 1}},
		{"canonical email and a single identifier", []models.Observation{
			obs(accountB, "signup", new(c1), nil),
			obs(accountA, "signup", new(c1), new(l3)),
		}, []models.AccountEmailFeature{feature(accountB, currentCanon)},
			canonicalSeed(t, accountB), defaultLimits,
			[]LinkedAccount{eB, indirect(eB, accountA, cookieOnly...)},
			Exploration{Queries: 3, IdentifierLookups: 1}},
		{"strongest path wins over the smallest intermediate", []models.Observation{
			obs(accountB, "signup", new(c2), new(l2)),
			obs(accountB, "login", new(c1), nil),
			obs(accountA, "signup", new(c1), new(l3)),
			obs(accountD, "signup", new(c4), new(l3)),
		}, []models.AccountEmailFeature{feature(accountB, "bob@example.com"), feature(accountD, currentCanon)},
			canonicalSeed(t, accountD), defaultLimits,
			// B -> A (100, then cookie 80) and D -> A (canonical 95, then
			// local storage 80) both score 0.9 * 80 = 72: the smallest
			// intermediate wins. (Before, browser-only paths had a fixed 50.)
			[]LinkedAccount{directB, eD, indirect(directB, accountA, cookieOnly...)},
			Exploration{Queries: 4, IdentifierLookups: 4, CanonicalEmailLookups: 1}},
		{"equal paths: smallest intermediate", []models.Observation{
			obs(accountD, "signup", new(c1), new(l1)),
			obs(accountB, "signup", new(c3), new(l3)),
			obs(accountA, "signup", new(c1), new(l3)),
		}, []models.AccountEmailFeature{feature(accountB, currentCanon), feature(accountD, currentCanon)},
			canonicalSeed(t, accountB, accountD), defaultLimits,
			[]LinkedAccount{eB, eD, indirect(eB, accountA, localOnly...)},
			Exploration{Queries: 3, IdentifierLookups: 4}},
		{"direct correlation takes precedence over a mixed path", []models.Observation{
			obs(accountA, "signup", new(c2), new(l4)),
			obs(accountB, "signup", new(c1), new(l1)),
			obs(accountA, "login", new(c1), new(l1)),
		}, []models.AccountEmailFeature{feature(accountB, currentCanon)},
			canonicalSeed(t, accountB), defaultLimits,
			[]LinkedAccount{link(accountA, cookieOnly...), eB},
			Exploration{Queries: 3, IdentifierLookups: 3}},
		{"browser and canonical email on the same first-level account", []models.Observation{
			obs(accountB, "signup", new(c2), new(l2)),
			obs(accountB, "login", new(c1), nil),
			obs(accountA, "signup", new(c1), nil),
		}, []models.AccountEmailFeature{feature(accountB, currentCanon)},
			canonicalSeed(t, accountB), defaultLimits,
			[]LinkedAccount{bothFamiliesB, bothFamiliesA},
			Exploration{Queries: 3, IdentifierLookups: 1}},
		{"weaker email links are never expanded", []models.Observation{
			obs(accountB, "signup", new(c1), new(l1)),
			obs(accountA, "signup", new(c1), new(l1)),
		}, []models.AccountEmailFeature{feature(accountB, "marcorossii@outlook.com")},
			EmailSeed{CanonicalEmail: currentCanon, Linked: []LinkedAccount{emailLink(t, "marcorossi@gmail.com", accountB, "marcorossii@outlook.com")}},
			defaultLimits, []LinkedAccount{}, Exploration{}},
		{"canonical emails are exact: similar ones never link", []models.Observation{
			obs(accountB, "signup", new(c2), new(l2)),
		}, []models.AccountEmailFeature{feature(accountB, otherCanon), feature(accountA, similarCanon)},
			EmailSeed{CanonicalEmail: currentCanon}, defaultLimits,
			[]LinkedAccount{directB},
			Exploration{Queries: 3, IdentifierLookups: 1, CanonicalEmailLookups: 1}},
		{"cycle B-A-D-B through mixed edges terminates without duplicates", []models.Observation{
			obs(accountB, "signup", new(c1), nil),
			obs(accountB, "login", new(c3), nil),
			obs(accountA, "signup", new(c1), nil),
			obs(accountD, "signup", new(c3), nil),
		}, []models.AccountEmailFeature{feature(accountB, currentCanon), feature(accountA, otherCanon), feature(accountD, otherCanon)},
			canonicalSeed(t, accountB), small(func(l *limits) { l.depth, l.queries = 10, 100 }),
			[]LinkedAccount{eB, indirect(eB, accountA, cookieOnly...), indirect(eB, accountD, cookieOnly...)},
			Exploration{Queries: 6, IdentifierLookups: 3, CanonicalEmailLookups: 1}},
		{"current account's canonical email is never looked up again", []models.Observation{},
			[]models.AccountEmailFeature{feature(current, currentCanon), feature(accountB, currentCanon)},
			canonicalSeed(t, accountB), defaultLimits,
			[]LinkedAccount{eB}, Exploration{Queries: 2}},
		{"identifier limit counts canonical emails, browser first", []models.Observation{
			obs(accountB, "signup", new(c2), new(l2)),
			obs(accountB, "login", new(c1), nil),
			obs(accountA, "signup", new(c1), nil),
		}, []models.AccountEmailFeature{feature(accountB, otherCanon), feature(accountD, otherCanon)},
			EmailSeed{CanonicalEmail: currentCanon}, small(func(l *limits) { l.identifiers = 1 }),
			[]LinkedAccount{directB, indirect(directB, accountA, cookieOnly...)},
			Exploration{Queries: 3, IdentifierLookups: 1, Truncated: true, TruncatedBy: TruncatedByIdentifierLookups}},
		{"query limit counts both families", []models.Observation{
			obs(accountB, "signup", new(c1), new(l1)),
			obs(accountA, "signup", new(c1), new(l1)),
		}, []models.AccountEmailFeature{feature(accountB, currentCanon)},
			canonicalSeed(t, accountB), small(func(l *limits) { l.queries = 3 }),
			[]LinkedAccount{eB},
			Exploration{Truncated: true, TruncatedBy: TruncatedByQueries}},
		{"account limit never drops first-level canonical matches", []models.Observation{
			obs(accountB, "signup", new(c1), new(l1)),
			obs(accountA, "signup", new(c1), new(l1)),
		}, []models.AccountEmailFeature{feature(accountB, currentCanon), feature(accountD, currentCanon)},
			canonicalSeed(t, accountB, accountD), small(func(l *limits) { l.accounts = 1 }),
			[]LinkedAccount{eB, eD},
			Exploration{Truncated: true, TruncatedBy: TruncatedByLinkedAccounts}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &emailStore{store: store{observations: tc.observations}, emails: tc.emails}
			history := s.matching(currentObs)
			got, stats, err := explore(currentObs, history, tc.seed, s.lookup(), tc.limits)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got  %+v\nwant %+v", got, tc.want)
			}
			if stats != tc.wantStats || s.queries != stats.Queries {
				t.Fatalf("stats %+v (store queries %d), want %+v", stats, s.queries, tc.wantStats)
			}
			if stats.Queries > tc.limits.queries || stats.IdentifierLookups > tc.limits.identifiers {
				t.Fatalf("limits exceeded: %+v", stats)
			}
			checkPaths(t, got)
		})
	}
}

// Mixed-signal path scores: weakest link with a 0.9 hop penalty, browser-only
// paths unchanged at 50.
func TestPathScore(t *testing.T) {
	canonical := []Signal{SignalCanonicalEmail}
	cases := []struct {
		name  string
		steps [][]Signal
		want  int
	}{
		{"canonical email (95) + both identifiers (100)", [][]Signal{canonical, both}, 86},
		{"both identifiers (100) + canonical email (95)", [][]Signal{both, canonical}, 86},
		{"canonical email (95) + single identifier (80)", [][]Signal{canonical, cookieOnly}, 72},
		{"single identifier (80) + canonical email (95)", [][]Signal{localOnly, canonical}, 72},
		// Intentional change: browser-only paths use the same rule (they
		// had a fixed 50).
		{"browser only, both identifiers", [][]Signal{both, both}, 90},
		{"browser only, single identifiers", [][]Signal{cookieOnly, localOnly}, 72},
		{"browser only, both then single", [][]Signal{both, localOnly}, 72},
		{"canonical email on both steps", [][]Signal{canonical, canonical}, 86},
		{"browser and canonical email on one edge: max, never summed", [][]Signal{append(slices.Clone(cookieOnly), SignalCanonicalEmail), both}, 86},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			steps := []PathStep{}
			for i, signals := range tc.steps {
				steps = append(steps, newStep(id(i), id(i+1), signals))
			}
			if got := roundScore(pathScore(steps)); got != tc.want {
				t.Fatalf("path score %d (%.3f), want %d", got, pathScore(steps), tc.want)
			}
		})
	}
	if edgeScore([]Signal{SignalCanonicalEmail}) != CanonicalEmailScore || edgeScore(both) != 100 ||
		edgeScore(cookieOnly) != 80 || edgeScore([]Signal{SignalEmailHandle}) != 0 {
		t.Fatal("edge scores")
	}
	// Fingerprint, network, address and weaker email evidence never
	// strengthen an edge.
	weak := []Signal{SignalFingerprintID, SignalDeviceHash, SignalShippingAddress, SignalIPAddress, SignalHTTPHeaders, SignalEmailHandle}
	if edgeScore(weak) != 0 || edgeScore(append(slices.Clone(cookieOnly), weak...)) != 80 {
		t.Fatal("non-traversable evidence changed an edge score")
	}
}

// The examples of the specification: contribution = correlation x weight,
// rounded only at the end.
func TestStatusWeightedRisk(t *testing.T) {
	canonical := emailLink(t, currentAddress, accountA, canonicalB)
	handle := emailLink(t, "marcorossi69@gmail.com", accountA, "marcorossi69@outlook.com")
	cases := []struct {
		name        string
		account     LinkedAccount
		statuses    []string
		correlation int
		want        int
		wantStatus  string
	}{
		// Both identifiers: 97.1 under the weighted model (100 before).
		{"97, approved", link(accountA, both...), []string{StatusApproved}, 97, 97, StatusPendingReview},
		{"97, pending_review", link(accountA, both...), []string{StatusPendingReview}, 97, 87, StatusPendingReview},
		{"95, approved", canonical, []string{StatusApproved}, 95, 95, StatusPendingReview},
		{"95, pending_review", canonical, []string{StatusPendingReview}, 95, 86, StatusPendingReview},
		// One identifier: 86.7 (80 before); 0.9 * 86.7 = 78.0 stays below 80.
		{"87, pending_review", link(accountA, cookieOnly...), []string{StatusPendingReview}, 87, 78, StatusApproved},
		// Handle: 75.1 (65 before).
		{"75, pending_review", handle, []string{StatusPendingReview}, 75, 68, StatusApproved},
		{"95, denied", canonical, []string{StatusDenied}, 95, 0, StatusApproved},
		{"95, no previous redemption", canonical, nil, 95, 0, StatusApproved},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			redemptions := []models.Redemption{}
			for _, status := range tc.statuses {
				redemptions = append(redemptions, redemption(accountA, promotion, status))
			}
			result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: []LinkedAccount{tc.account}, LinkedRedemptions: redemptions})
			a := result.PotentialLinkedAccounts[0]
			if result.RiskScore != tc.want || result.Status != tc.wantStatus || a.CorrelationScore != tc.correlation || a.RiskContribution != tc.want {
				t.Fatalf("risk=%d status=%s correlation=%d contribution=%d", result.RiskScore, result.Status, a.CorrelationScore, a.RiskContribution)
			}
			wantStatus := StatusNone
			if len(tc.statuses) > 0 {
				wantStatus = tc.statuses[0]
			}
			if a.PreviousRedemptionStatus != wantStatus || a.StatusWeight != statusWeight(wantStatus) {
				t.Fatalf("status %q weight %v", a.PreviousRedemptionStatus, a.StatusWeight)
			}
			if (len(result.Reasons) == 1) != (tc.want > 0) || result.Scoring.MultiplicityBonus != 0 {
				t.Fatalf("reasons %+v", result.Reasons)
			}
		})
	}
}

// Per account: approved takes precedence over pending_review, repeated
// attempts never add weight, denied and other promotions add nothing, and the
// risk scores of previous assessments are never reused.
func TestPreviousRedemptionStatus(t *testing.T) {
	r := func(promotionID uuid.UUID, status string, riskScore int) models.Redemption {
		red := redemption(accountA, promotionID, status)
		red.RiskScore = riskScore
		return red
	}
	cases := []struct {
		name        string
		redemptions []models.Redemption
		wantStatus  string
		wantRisk    int
		wantCode    string
	}{
		{"approved", []models.Redemption{r(promotion, StatusApproved, 0)}, StatusApproved, 97, ReasonLinkedAccountPreviousRedemption},
		{"pending_review", []models.Redemption{r(promotion, StatusPendingReview, 100)}, StatusPendingReview, 87, ReasonLinkedAccountPendingReview},
		{"denied", []models.Redemption{r(promotion, StatusDenied, 100)}, StatusDenied, 0, ""},
		{"no previous redemption", nil, StatusNone, 0, ""},
		{"multiple pending_review attempts never accumulate", []models.Redemption{
			r(promotion, StatusPendingReview, 100), r(promotion, StatusPendingReview, 100), r(promotion, StatusPendingReview, 100),
		}, StatusPendingReview, 87, ReasonLinkedAccountPendingReview},
		{"approved takes precedence over pending_review", []models.Redemption{
			r(promotion, StatusPendingReview, 100), r(promotion, StatusApproved, 0), r(promotion, StatusPendingReview, 100),
		}, StatusApproved, 97, ReasonLinkedAccountPreviousRedemption},
		{"pending_review takes precedence over denied", []models.Redemption{
			r(promotion, StatusDenied, 100), r(promotion, StatusPendingReview, 100),
		}, StatusPendingReview, 87, ReasonLinkedAccountPendingReview},
		{"different promotion", []models.Redemption{
			r(otherPromotion, StatusApproved, 0), r(otherPromotion, StatusPendingReview, 100),
		}, StatusNone, 0, ""},
		{"different promotion approved, this one pending", []models.Redemption{
			r(otherPromotion, StatusApproved, 0), r(promotion, StatusPendingReview, 100),
		}, StatusPendingReview, 87, ReasonLinkedAccountPendingReview},
		{"unknown statuses are ignored", []models.Redemption{r(promotion, "cancelled", 100)}, StatusNone, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := AssessRedemption(RedemptionAttempt{PromotionID: promotion,
				LinkedAccounts: []LinkedAccount{link(accountA, both...)}, LinkedRedemptions: tc.redemptions})
			a := result.PotentialLinkedAccounts[0]
			if a.PreviousRedemptionStatus != tc.wantStatus || result.RiskScore != tc.wantRisk || a.RiskContribution != tc.wantRisk {
				t.Fatalf("status=%s risk=%d contribution=%d", a.PreviousRedemptionStatus, result.RiskScore, a.RiskContribution)
			}
			codes := []string{}
			for _, reason := range result.Reasons {
				codes = append(codes, reason.Code)
			}
			want := []string{}
			if tc.wantCode != "" {
				want = []string{tc.wantCode}
			}
			if !reflect.DeepEqual(codes, want) {
				t.Fatalf("reasons %v, want %v", codes, want)
			}
		})
	}
}

// A chain of accounts each sent to review because of the previous one: every
// assessment uses only its own correlation and the previous status, so a
// pending review never amplifies (nor compounds) historical risk scores.
func TestPendingReviewDoesNotAmplify(t *testing.T) {
	// X1 approved; X2 shares both identifiers with X1; X3 with X2 only; X4
	// with X3 only. Stored risk scores are deliberately extreme.
	x1, x2, x3 := id(11), id(12), id(13)
	history := []models.Redemption{
		{AccountID: x1, PromotionID: promotion, Status: StatusApproved, RiskScore: 0},
	}
	assess := func(linked uuid.UUID) Result {
		return AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{link(linked, both...)},
			LinkedRedemptions: history})
	}

	r2 := assess(x1)
	history = append(history, models.Redemption{AccountID: x2, PromotionID: promotion, Status: r2.Status, RiskScore: r2.RiskScore})
	r3 := assess(x2)
	history = append(history, models.Redemption{AccountID: x3, PromotionID: promotion, Status: r3.Status, RiskScore: 100})
	history = append(history, models.Redemption{AccountID: x3, PromotionID: promotion, Status: r3.Status, RiskScore: 100})
	r4 := assess(x3)

	if r2.RiskScore != 97 || r2.Status != StatusPendingReview {
		t.Fatalf("X2 %+v", r2)
	}
	if r3.RiskScore != 87 || r4.RiskScore != 87 || r3.Status != StatusPendingReview || r4.Status != StatusPendingReview {
		t.Fatalf("X3 %d %s, X4 %d %s: want 87 at every step", r3.RiskScore, r3.Status, r4.RiskScore, r4.Status)
	}

	// Many linked accounts pending review: the strongest (0.9 * 97.1 = 87.4)
	// plus a bounded multiplicity bonus (5 * log2(1 + 2 * 0.874) = 7.3),
	// never a sum. Each account counts once despite its repeated attempts.
	linked := []LinkedAccount{link(accountA, both...), link(accountB, both...), link(accountC, both...)}
	redemptions := []models.Redemption{}
	for _, a := range linked {
		redemptions = append(redemptions, redemption(a.AccountID, promotion, StatusPendingReview), redemption(a.AccountID, promotion, StatusPendingReview))
	}
	result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked, LinkedRedemptions: redemptions})
	if result.RiskScore != 95 || len(result.Reasons) != 4 || result.Scoring.QualifyingAccounts != 2 {
		t.Fatalf("risk %d reasons %d", result.RiskScore, len(result.Reasons))
	}
}

// The scenario that motivated the change, end to end through the engine:
// A redeemed, B (same browser as A) is pending review, C (isolated browser)
// has B's canonical email.
func TestMixedSignalScenario(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	s := &emailStore{store: store{observations: []models.Observation{
		obs(accountA, "signup", new(c1), new(l1)),
		obs(accountA, "redeem", new(c1), new(l1)),
		obs(accountB, "signup", new(c1), new(l1)),
		obs(accountB, "redeem", new(c1), new(l1)),
	}}, emails: []models.AccountEmailFeature{
		feature(current, currentCanon), feature(accountA, otherCanon), feature(accountB, currentCanon),
	}}
	byEmail := FindEmailLinkedAccounts(current, emailFeatures(t, currentAddress),
		[]EmailCandidate{{accountB, emailFeatures(t, canonicalB)}})
	graph, stats, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), EmailSeed{currentCanon, byEmail}, s.lookup())
	if err != nil {
		t.Fatal(err)
	}
	linked := MergeLinkedAccounts(graph, byEmail)
	if stats.Queries > MaxGraphQueries || len(linked) != 2 {
		t.Fatalf("stats %+v linked %+v", stats, linked)
	}

	cases := []struct {
		name        string
		redemptions []models.Redemption
		wantRisk    int
		wantStatus  string
		wantCodes   []string
	}{
		{"B pending, A approved", []models.Redemption{
			redemption(accountA, promotion, StatusApproved), redemption(accountB, promotion, StatusPendingReview),
			// B gives the base (0.9 * 95.3 = 85.7); A (85.5) adds
			// 5 * log2(1 + 0.855) = 4.5.
		}, 90, StatusPendingReview, []string{ReasonEmailLinkedAccountPendingReview, ReasonMixedSignalLinkedAccountRedemption, ReasonMultipleLinkedAccounts}},
		{"B pending only", []models.Redemption{redemption(accountB, promotion, StatusPendingReview)},
			86, StatusPendingReview, []string{ReasonEmailLinkedAccountPendingReview}},
		{"A approved only", []models.Redemption{redemption(accountA, promotion, StatusApproved)},
			86, StatusPendingReview, []string{ReasonMixedSignalLinkedAccountRedemption}},
		{"A pending only: 85.5 x 0.9", []models.Redemption{redemption(accountA, promotion, StatusPendingReview)},
			77, StatusApproved, []string{ReasonMixedSignalLinkedAccountPendingReview}},
		{"no previous redemption", nil, 0, StatusApproved, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked, LinkedRedemptions: tc.redemptions})
			codes := []string{}
			for _, r := range result.Reasons {
				codes = append(codes, r.Code)
			}
			if result.RiskScore != tc.wantRisk || result.Status != tc.wantStatus || !reflect.DeepEqual(codes, tc.wantCodes) {
				t.Fatalf("risk=%d status=%s codes=%v", result.RiskScore, result.Status, codes)
			}
		})
	}

	result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked, LinkedRedemptions: []models.Redemption{
		redemption(accountA, promotion, StatusApproved), redemption(accountB, promotion, StatusPendingReview),
	}})
	b, a := result.PotentialLinkedAccounts[0], result.PotentialLinkedAccounts[1]

	// B: direct canonical email link, depth 1, signals and evidence from the merge.
	if b.AccountID != accountB || b.CorrelationType != CorrelationEmail || b.Depth != 1 || !reflect.DeepEqual(b.Path, []uuid.UUID{current, accountB}) ||
		b.MatchingSignals[0] != SignalCanonicalEmail || b.EmailEvidence == nil || b.CorrelationScore != 95 ||
		b.PreviousRedemptionStatus != StatusPendingReview || b.StatusWeight != 0.9 || b.RiskContribution != 86 {
		t.Fatalf("B %+v", b)
	}
	// A: indirect through B; no signal claimed as shared with C.
	wantSteps := []PathStep{
		{current, accountB, []Signal{SignalCanonicalEmail}, CanonicalEmailScore},
		{accountB, accountA, both, 100},
	}
	if a.AccountID != accountA || a.CorrelationType != CorrelationIndirect || a.Depth != 2 || len(a.MatchingSignals) != 0 ||
		!reflect.DeepEqual(a.PathEvidence, wantSteps) || a.PathScore != 86 || a.CorrelationScore != 86 ||
		a.PreviousRedemptionStatus != StatusApproved || a.StatusWeight != 1 || a.RiskContribution != 86 {
		t.Fatalf("A %+v", a)
	}
	// The mixed reason explains the path, each edge and the contribution.
	reason := result.Reasons[1]
	if *reason.MatchedAccountID != accountA || reason.MatchingSignals != nil || !reflect.DeepEqual(reason.PathEvidence, wantSteps) ||
		reason.PathScore != 86 || reason.Score != 86 || reason.Depth != 2 || len(reason.Path) != 3 ||
		reason.PreviousRedemptionStatus != StatusApproved || reason.StatusWeight != 1 || reason.RiskContribution != 86 {
		t.Fatalf("mixed reason %+v", reason)
	}
	pending := result.Reasons[0]
	if pending.PreviousRedemptionStatus != StatusPendingReview || pending.StatusWeight != 0.9 || pending.RiskContribution != 86 ||
		pending.Score != 95 || pending.EmailEvidence == nil {
		t.Fatalf("pending reason %+v", pending)
	}
}

// Opposite direction: C shares a browser with B; B has A's canonical email.
func TestMixedSignalOppositeDirection(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	s := &emailStore{store: store{observations: []models.Observation{
		obs(accountB, "signup", new(c2), new(l2)),
	}}, emails: []models.AccountEmailFeature{
		feature(current, currentCanon), feature(accountA, otherCanon), feature(accountB, otherCanon),
	}}
	graph, _, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), EmailSeed{CanonicalEmail: currentCanon}, s.lookup())
	if err != nil {
		t.Fatal(err)
	}
	result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: MergeLinkedAccounts(graph, nil),
		LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}})
	if result.RiskScore != 86 || result.Status != StatusPendingReview || len(result.Reasons) != 1 ||
		result.Reasons[0].Code != ReasonMixedSignalLinkedAccountRedemption || result.Reasons[0].PathEvidence[1].MatchingSignals[0] != SignalCanonicalEmail {
		t.Fatalf("result %+v", result)
	}
}

// The result must not depend on the order of the stored data.
func TestExploreMultiSignalDeterministic(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	observations := []models.Observation{
		obs(accountB, "signup", new(c2), new(l2)),
		obs(accountB, "login", new(c1), nil),
		obs(accountA, "signup", new(c1), new(l3)),
		obs(accountD, "signup", new(c4), new(l3)),
		obs(accountE, "signup", new(c4), nil),
		obs(accountF, "signup", new(c1), nil),
	}
	emails := []models.AccountEmailFeature{
		feature(accountB, "bob@example.com"), feature(accountD, currentCanon), feature(accountC, currentCanon),
		feature(accountE, "bob@example.com"), feature(accountF, currentCanon),
	}
	run := func(observations []models.Observation, emails []models.AccountEmailFeature) []LinkedAccount {
		s := &emailStore{store: store{observations: observations}, emails: emails}
		got, _, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), canonicalSeed(t, accountF, accountD, accountC), s.lookup())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := run(observations, emails)
	checkPaths(t, want)

	for i := range len(observations) {
		rotated := append(slices.Clone(observations[i:]), observations[:i]...)
		slices.Reverse(rotated)
		rotatedEmails := append(slices.Clone(emails[i%len(emails):]), emails[:i%len(emails)]...)
		if got := run(rotated, rotatedEmails); !reflect.DeepEqual(got, want) {
			t.Fatalf("order-dependent result:\n%+v\n%+v", got, want)
		}
	}
}

// Email lookup failures are returned, never hidden in a partial result; and
// without email lookups canonical matches are not graph nodes.
func TestExploreMultiSignalLookup(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	s := &emailStore{store: store{observations: []models.Observation{obs(accountB, "signup", new(c1), new(l1)), obs(accountA, "signup", new(c1), nil)}},
		emails: []models.AccountEmailFeature{feature(accountB, currentCanon)}, emailErr: errors.New("database down")}
	if linked, _, err := ExploreLinkedAccounts(currentObs, nil, canonicalSeed(t, accountB), s.lookup()); err == nil || linked != nil {
		t.Fatalf("got %+v err=%v, want error", linked, err)
	}

	s.emailErr = nil
	linked, stats, err := ExploreLinkedAccounts(currentObs, nil, canonicalSeed(t, accountB), s.store.lookup())
	if err != nil || len(linked) != 0 || stats != (Exploration{}) {
		t.Fatalf("browser-only lookup: %+v %+v %v", linked, stats, err)
	}
}
