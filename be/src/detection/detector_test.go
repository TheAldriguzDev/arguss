package detection

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// id returns a fixed UUID, so expected orderings are predictable.
func id(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012d", n))
}

// Fixed accounts and identifiers.
var (
	current, accountA, accountB, accountC = id(1), id(2), id(3), id(4)
	accountD, accountE, accountF          = id(5), id(6), id(7)
	device, local                         = id(100), id(101)
	otherDevice, otherLocal               = id(200), id(201)
	promotion, otherPromotion             = id(300), id(301)
)

// obs builds a historical observation.
func obs(accountID uuid.UUID, eventType string, deviceID, localID *uuid.UUID) models.Observation {
	return models.Observation{ID: uuid.New(), AccountID: accountID, EventType: eventType, DeviceCookieID: deviceID, LocalStorageID: localID}
}

// link builds an expected direct linked account of the current account.
func link(accountID uuid.UUID, signals ...Signal) LinkedAccount {
	if signals == nil {
		signals = []Signal{}
	}
	return LinkedAccount{
		AccountID:       accountID,
		CorrelationType: CorrelationDirect,
		Depth:           1,
		MatchingSignals: signals,
		Path:            []uuid.UUID{current, accountID},
	}
}

// redemption builds a redemption of a linked account.
func redemption(accountID, promotionID uuid.UUID, status string) models.Redemption {
	return models.Redemption{ID: uuid.New(), AccountID: accountID, PromotionID: promotionID, Status: status}
}

var (
	both       = []Signal{SignalDeviceCookieID, SignalLocalStorageID}
	cookieOnly = []Signal{SignalDeviceCookieID}
	localOnly  = []Signal{SignalLocalStorageID}
)

func TestFindLinkedAccounts(t *testing.T) {
	currentObs := obs(current, "redeem", new(device), new(local))

	cases := []struct {
		name    string
		current models.Observation
		history []models.Observation
		want    []LinkedAccount
	}{
		{"no historical observations", currentObs, nil, []LinkedAccount{}},
		{"no matching identifiers", currentObs, []models.Observation{
			obs(accountA, "signup", new(otherDevice), new(otherLocal)),
		}, []LinkedAccount{}},
		{"cookie only", currentObs, []models.Observation{
			obs(accountA, "signup", new(device), new(otherLocal)),
		}, []LinkedAccount{link(accountA, cookieOnly...)}},
		{"local storage only", currentObs, []models.Observation{
			obs(accountA, "login", new(otherDevice), new(local)),
		}, []LinkedAccount{link(accountA, localOnly...)}},
		{"both in the same observation", currentObs, []models.Observation{
			obs(accountA, "redeem", new(device), new(local)),
		}, []LinkedAccount{link(accountA, both...)}},
		{"both across different observations", currentObs, []models.Observation{
			obs(accountA, "signup", new(device), new(otherLocal)),
			obs(accountA, "login", new(otherDevice), new(local)),
		}, []LinkedAccount{link(accountA, both...)}},
		{"duplicate observations do not add strength", currentObs, []models.Observation{
			obs(accountA, "signup", new(device), new(otherLocal)),
			obs(accountA, "login", new(device), new(otherLocal)),
			obs(accountA, "redeem", new(device), new(otherLocal)),
		}, []LinkedAccount{link(accountA, cookieOnly...)}},
		{"current account is excluded", currentObs, []models.Observation{
			obs(current, "signup", new(device), new(local)),
			obs(current, "login", new(device), new(local)),
		}, []LinkedAccount{}},
		{"missing identifiers never match", obs(current, "redeem", nil, nil), []models.Observation{
			obs(accountA, "signup", nil, nil),
			obs(accountB, "signup", new(device), new(local)),
		}, []LinkedAccount{}},
		{"missing historical identifier does not match", currentObs, []models.Observation{
			obs(accountA, "signup", nil, new(local)),
		}, []LinkedAccount{link(accountA, localOnly...)}},
		{"nil UUIDs never match", obs(current, "redeem", new(uuid.Nil), new(uuid.Nil)), []models.Observation{
			obs(accountA, "signup", new(uuid.Nil), new(uuid.Nil)),
		}, []LinkedAccount{}},
		{"multiple accounts sorted by ID", currentObs, []models.Observation{
			obs(accountC, "signup", new(device), new(otherLocal)),
			obs(accountA, "signup", new(device), new(local)),
			obs(accountB, "login", new(otherDevice), new(local)),
		}, []LinkedAccount{link(accountA, both...), link(accountB, localOnly...), link(accountC, cookieOnly...)}},
		{"identifiers matching different accounts stay separate", currentObs, []models.Observation{
			obs(accountA, "signup", new(device), new(otherLocal)),
			obs(accountB, "signup", new(otherDevice), new(local)),
		}, []LinkedAccount{link(accountA, cookieOnly...), link(accountB, localOnly...)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FindLinkedAccounts(tc.current, tc.history)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// The result must not depend on the order of the historical observations.
func TestFindLinkedAccountsDeterministic(t *testing.T) {
	currentObs := obs(current, "redeem", new(device), new(local))
	history := []models.Observation{
		obs(accountC, "login", new(otherDevice), new(local)),
		obs(accountB, "signup", new(device), new(otherLocal)),
		obs(accountA, "signup", new(device), new(otherLocal)),
		obs(accountA, "login", new(otherDevice), new(local)),
	}
	want := FindLinkedAccounts(currentObs, history)

	for i := range 20 {
		reversed := make([]models.Observation, 0, len(history))
		for j := len(history) - 1; j >= 0; j-- {
			reversed = append(reversed, history[(j+i)%len(history)])
		}
		if got := FindLinkedAccounts(currentObs, reversed); !reflect.DeepEqual(got, want) {
			t.Fatalf("order-dependent result: %+v vs %+v", got, want)
		}
	}
}

func TestLinkedAccountIDs(t *testing.T) {
	got := LinkedAccountIDs([]LinkedAccount{link(accountA, both...), link(accountB, localOnly...)})
	if !reflect.DeepEqual(got, []uuid.UUID{accountA, accountB}) {
		t.Fatalf("got %v", got)
	}
	if got := LinkedAccountIDs(nil); got == nil || len(got) != 0 {
		t.Fatalf("expected empty slice, got %#v", got)
	}
}

// withoutScores returns a copy of the linked accounts without the
// correlation scores, statuses, weights and contributions set by
// AssessRedemption.
func withoutScores(linked []LinkedAccount) []LinkedAccount {
	stripped := []LinkedAccount{}
	for _, account := range linked {
		account.CorrelationScore, account.Correlation, account.PreviousRedemptionStatus = 0, nil, ""
		account.StatusWeight, account.RiskContribution = 0, 0
		stripped = append(stripped, account)
	}
	return stripped
}

// correlationScores returns the correlation score of each linked account.
func correlationScores(linked []LinkedAccount) []int {
	scores := []int{}
	for _, account := range linked {
		scores = append(scores, account.CorrelationScore)
	}
	return scores
}

// reasonSummary is the comparable part of a reason.
type reasonSummary struct {
	code    string
	account uuid.UUID
	signals int
}

func summarize(reasons []Reason) []reasonSummary {
	summary := []reasonSummary{}
	for _, r := range reasons {
		s := reasonSummary{code: r.Code, signals: len(r.MatchingSignals)}
		if r.MatchedAccountID != nil {
			s.account = *r.MatchedAccountID
		}
		summary = append(summary, s)
	}
	return summary
}

func TestAssessRedemption(t *testing.T) {
	linkedA := link(accountA, both...)
	linkedB := link(accountB, cookieOnly...)
	linkedC := link(accountC, localOnly...)
	// Indirect accounts reached through A on both signals at every step.
	indirectD := indirect(linkedA, accountD, both...)
	indirectE := indirect(linkedA, accountE, both...)
	duplicate := reasonSummary{code: ReasonDuplicateRedemption}
	byA := reasonSummary{ReasonLinkedAccountPreviousRedemption, accountA, 2}
	byB := reasonSummary{ReasonLinkedAccountPreviousRedemption, accountB, 1}
	byD := reasonSummary{ReasonIndirectLinkedAccountRedemption, accountD, 0}
	byE := reasonSummary{ReasonIndirectLinkedAccountRedemption, accountE, 0}
	multiple := reasonSummary{code: ReasonMultipleLinkedAccounts}

	cases := []struct {
		name        string
		attempt     RedemptionAttempt
		wantScore   int
		wantStatus  string
		wantReasons []reasonSummary
	}{
		{"no linked accounts", RedemptionAttempt{PromotionID: promotion},
			0, StatusApproved, []reasonSummary{}},
		{"linked accounts without redemptions", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, linkedB}},
			0, StatusApproved, []reasonSummary{}},
		{"linked account redeemed, both signals", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}},
			97, StatusPendingReview, []reasonSummary{byA}},
		{"linked account redeemed, cookie only", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedB},
			LinkedRedemptions: []models.Redemption{redemption(accountB, promotion, StatusApproved)}},
			87, StatusPendingReview, []reasonSummary{byB}},
		{"linked account redeemed, local storage only", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedC},
			LinkedRedemptions: []models.Redemption{redemption(accountC, promotion, StatusApproved)}},
			87, StatusPendingReview, []reasonSummary{{ReasonLinkedAccountPreviousRedemption, accountC, 1}}},
		{"redemption of a different promotion", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA},
			LinkedRedemptions: []models.Redemption{redemption(accountA, otherPromotion, StatusApproved)}},
			0, StatusApproved, []reasonSummary{}},
		// Intentional change: a previous pending review now weighs 0.9
		// (it scored 0 before). Denied attempts still add nothing.
		{"pending and denied redemptions: pending weighs 0.9", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA},
			LinkedRedemptions: []models.Redemption{
				redemption(accountA, promotion, StatusPendingReview),
				redemption(accountA, promotion, StatusDenied),
			}},
			87, StatusPendingReview, []reasonSummary{{ReasonLinkedAccountPendingReview, accountA, 2}}},
		{"denied redemptions only", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusDenied)}},
			0, StatusApproved, []reasonSummary{}},
		{"redemption of a non-linked account", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA},
			LinkedRedemptions: []models.Redemption{redemption(accountB, promotion, StatusApproved)}},
			0, StatusApproved, []reasonSummary{}},
		// Intentional change: the strongest contribution (97.1) plus the
		// multiplicity bonus of B (5 * log2(1 + 0.867) = 4.5), capped at 100.
		{"strongest contribution plus bounded multiplicity bonus", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, linkedB},
			LinkedRedemptions: []models.Redemption{
				redemption(accountB, promotion, StatusApproved),
				redemption(accountA, promotion, StatusApproved),
			}},
			100, StatusPendingReview, []reasonSummary{byA, byB, multiple}},
		// Intentional change: 86.7 + 4.5, no longer the maximum alone.
		{"two single-signal accounts: 86.7 plus multiplicity", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedB, linkedC},
			LinkedRedemptions: []models.Redemption{
				redemption(accountB, promotion, StatusApproved),
				redemption(accountC, promotion, StatusApproved),
			}},
			91, StatusPendingReview, []reasonSummary{byB, {ReasonLinkedAccountPreviousRedemption, accountC, 1}, multiple}},
		{"duplicate redemption", RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true},
			0, StatusDenied, []reasonSummary{duplicate}},
		{"duplicate redemption with abuse evidence", RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true,
			LinkedAccounts:    []LinkedAccount{linkedA, linkedB},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}},
			97, StatusDenied, []reasonSummary{duplicate, byA}},
		{"indirect account without redemption", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD}},
			0, StatusApproved, []reasonSummary{}},
		// Intentional change: browser-only paths use 0.9 * weakest edge (90
		// here) instead of a fixed 50, so they reach the review threshold.
		{"indirect account redeemed: 90 and pending review", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{redemption(accountD, promotion, StatusApproved)}},
			90, StatusPendingReview, []reasonSummary{byD}},
		// The indirect pending review adds 90 * 0.9.
		{"indirect pending, denied or other promotion redemptions", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{
				redemption(accountD, promotion, StatusPendingReview),
				redemption(accountD, promotion, StatusDenied),
				redemption(accountD, otherPromotion, StatusApproved),
			}},
			81, StatusPendingReview, []reasonSummary{{ReasonIndirectLinkedAccountPendingReview, accountD, 0}}},
		{"indirect denied or other promotion redemptions", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{
				redemption(accountD, promotion, StatusDenied),
				redemption(accountD, otherPromotion, StatusApproved),
			}},
			0, StatusApproved, []reasonSummary{}},
		// 90 + 5 * log2(1 + 0.9) = 94.6.
		{"several indirect accounts redeemed: multiplicity", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD, indirectE},
			LinkedRedemptions: []models.Redemption{
				redemption(accountE, promotion, StatusApproved),
				redemption(accountD, promotion, StatusApproved),
			}},
			95, StatusPendingReview, []reasonSummary{byD, byE, multiple}},
		{"direct and indirect redeemed: strongest plus multiplicity", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{
				redemption(accountD, promotion, StatusApproved),
				redemption(accountA, promotion, StatusApproved),
			}},
			100, StatusPendingReview, []reasonSummary{byA, byD, multiple}},
		// D's path is 0.9 * min(80, 100) = 72, below the multiplicity
		// threshold: it adds no bonus to B's 86.7.
		{"single-signal direct and weaker indirect redeemed: 87", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedB, indirect(linkedB, accountD, both...)},
			LinkedRedemptions: []models.Redemption{
				redemption(accountB, promotion, StatusApproved),
				redemption(accountD, promotion, StatusApproved),
			}},
			87, StatusPendingReview, []reasonSummary{byB, byD}},
		{"duplicate redemption with indirect evidence", RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true,
			LinkedAccounts:    []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{redemption(accountD, promotion, StatusApproved)}},
			90, StatusDenied, []reasonSummary{duplicate, byD}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := AssessRedemption(tc.attempt)
			if result.RiskScore != tc.wantScore || result.Status != tc.wantStatus {
				t.Fatalf("score=%d status=%s, want %d %s", result.RiskScore, result.Status, tc.wantScore, tc.wantStatus)
			}
			if got := summarize(result.Reasons); !reflect.DeepEqual(got, tc.wantReasons) {
				t.Fatalf("reasons %+v\nwant %+v", got, tc.wantReasons)
			}
			// Linked accounts are always reported, whatever the decision.
			wantLinked := tc.attempt.LinkedAccounts
			if wantLinked == nil {
				wantLinked = []LinkedAccount{}
			}
			if !reflect.DeepEqual(withoutScores(result.PotentialLinkedAccounts), wantLinked) {
				t.Fatalf("linked %+v want %+v", result.PotentialLinkedAccounts, wantLinked)
			}
		})
	}
}

// Cookie and local storage matching two different accounts that both redeemed
// the promotion must not be combined into one "both identifiers" link: each
// scores 86.7, and the second only adds a bounded multiplicity bonus (91).
func TestSplitIdentifiersDoNotReachFullScore(t *testing.T) {
	currentObs := obs(current, "redeem", new(device), new(local))
	linked := FindLinkedAccounts(currentObs, []models.Observation{
		obs(accountA, "signup", new(device), new(otherLocal)),
		obs(accountB, "signup", new(otherDevice), new(local)),
	})

	result := AssessRedemption(RedemptionAttempt{
		PromotionID:    promotion,
		LinkedAccounts: linked,
		LinkedRedemptions: []models.Redemption{
			redemption(accountA, promotion, StatusApproved),
			redemption(accountB, promotion, StatusApproved),
		},
	})
	if result.RiskScore != 91 || result.Status != StatusPendingReview || len(result.Reasons) != 3 {
		t.Fatalf("got %+v", result)
	}
}

// Serialized linked accounts: current -> A directly, current -> A -> B
// indirectly, both signals on every step.
var (
	directJSON = `{"accountId":"` + accountA.String() + `","correlationType":"direct","depth":1,` +
		`"matchingSignals":["device_cookie_id","local_storage_id"],` +
		`"path":["` + current.String() + `","` + accountA.String() + `"],"correlationScore":97,`
	indirectPathJSON = `"path":["` + current.String() + `","` + accountA.String() + `","` + accountB.String() + `"],` +
		`"pathEvidence":[` +
		`{"fromAccountId":"` + current.String() + `","toAccountId":"` + accountA.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":100},` +
		`{"fromAccountId":"` + accountA.String() + `","toAccountId":"` + accountB.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":100}],` +
		`"pathScore":90`
	indirectJSON = `{"accountId":"` + accountB.String() + `","correlationType":"indirect","depth":2,"matchingSignals":[],` +
		indirectPathJSON + `,"correlationScore":90,`
	noRedemptionJSON = `"previousRedemptionStatus":"none","statusWeight":0,"riskContribution":0}`
)

// scoringEnd marks the end of an expected result, where its scoring summary
// goes.
const scoringEnd = "<scoring>"

// withoutBreakdowns returns a copy of the result without the correlation
// breakdowns of its linked accounts.
func withoutBreakdowns(result Result) Result {
	result.PotentialLinkedAccounts = slices.Clone(result.PotentialLinkedAccounts)
	for i := range result.PotentialLinkedAccounts {
		result.PotentialLinkedAccounts[i].Correlation = nil
	}
	return result
}

func TestResultJSON(t *testing.T) {
	cases := []struct {
		name   string
		result Result
		want   string
	}{
		{"empty arrays, never null", AssessRedemption(RedemptionAttempt{PromotionID: promotion}),
			`{"riskScore":0,"status":"approved","reasons":[],"potentialLinkedAccounts":[]` + scoringEnd},
		{"linked accounts without redemptions", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{link(accountA, both...)}}),
			`{"riskScore":0,"status":"approved","reasons":[],"potentialLinkedAccounts":[` + directJSON + noRedemptionJSON + `]` + scoringEnd},
		{"linked account redeemed", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{link(accountA, both...)},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}}),
			`{"riskScore":97,"status":"pending_review","reasons":[{"code":"linked_account_previous_redemption",` +
				`"description":"A potentially linked account has already redeemed this promotion.",` +
				`"matchedAccountId":"` + accountA.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":97,` +
				`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":97}],` +
				`"potentialLinkedAccounts":[` + directJSON + `"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":97}]` + scoringEnd},
		{"linked account pending review", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{link(accountA, both...)},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusPendingReview)}}),
			`{"riskScore":87,"status":"pending_review","reasons":[{"code":"linked_account_previous_pending_review",` +
				`"description":"A potentially linked account has a previous attempt to redeem this promotion pending review (a suspicious attempt, not confirmed abuse).",` +
				`"matchedAccountId":"` + accountA.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":97,` +
				`"previousRedemptionStatus":"pending_review","statusWeight":0.9,"riskContribution":87}],` +
				`"potentialLinkedAccounts":[` + directJSON + `"previousRedemptionStatus":"pending_review","statusWeight":0.9,"riskContribution":87}]` + scoringEnd},
		{"indirect account redeemed", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{link(accountA, both...), indirect(link(accountA, both...), accountB, both...)},
			LinkedRedemptions: []models.Redemption{redemption(accountB, promotion, StatusApproved)}}),
			`{"riskScore":90,"status":"pending_review","reasons":[{"code":"indirectly_linked_account_previous_redemption",` +
				`"description":"An indirectly linked account has already redeemed this promotion.",` +
				`"matchedAccountId":"` + accountB.String() + `","depth":2,` + indirectPathJSON + `,"score":90,` +
				`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":90}],` +
				`"potentialLinkedAccounts":[` + directJSON + noRedemptionJSON + `,` + indirectJSON +
				`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":90}]` + scoringEnd},
		{"duplicate reason omits account and signals", AssessRedemption(RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true}),
			`{"riskScore":0,"status":"denied","reasons":[{"code":"duplicate_redemption",` +
				`"description":"This account has already redeemed this promotion."}],"potentialLinkedAccounts":[]` + scoringEnd},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// The breakdown and scoring values are checked in model_test.go;
			// here only their place in the document.
			scoring, err := json.Marshal(tc.result.Scoring)
			if err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(withoutBreakdowns(tc.result))
			if err != nil {
				t.Fatal(err)
			}
			if want := strings.Replace(tc.want, scoringEnd, `,"scoring":`+string(scoring)+`}`, 1); string(got) != want {
				t.Fatalf("got  %s\nwant %s", got, want)
			}
		})
	}
}

// Supporting signals strengthen a link but never create one.
func TestFindLinkedAccountsSignals(t *testing.T) {
	str := func(s string) *string { return &s }
	address := NormalizeAddress(models.Address{Street: "Via Roma", Number: "12", PostalCode: "20133", City: "Milano", Country: "IT"})
	typo := NormalizeAddress(models.Address{Street: "V. Rome", Number: "12", PostalCode: "20 133", City: "Milan", Country: "it"})
	network := func(o models.Observation) models.Observation {
		o.IPAddress, o.UserAgent, o.AcceptLanguage = str("1.2.3.4"), str("Chrome"), str("it-IT")
		return o
	}
	// Visitor IDs are compared only with the same FingerprintJS version.
	currentObs := network(models.Observation{AccountID: current, FingerprintID: str("fp"), FingerprintVersion: str("5.3.0"), DeviceHash: str("dev"), NormalizedAddress: &address})

	got := FindLinkedAccounts(currentObs, []models.Observation{
		network(models.Observation{AccountID: accountA, FingerprintID: str("fp"), FingerprintVersion: str("5.3.0"), DeviceHash: str("dev")}),
		models.Observation{AccountID: accountB, DeviceHash: str("dev"), NormalizedAddress: &typo},
		network(models.Observation{AccountID: accountC}),
	})
	want := []LinkedAccount{
		link(accountA, SignalFingerprintID, SignalDeviceHash, SignalIPAddress, SignalHTTPHeaders),
		link(accountB, SignalDeviceHash, SignalShippingAddress),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}
