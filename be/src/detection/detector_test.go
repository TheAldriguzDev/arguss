package detection

import (
	"encoding/json"
	"fmt"
	"reflect"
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
		account.CorrelationScore, account.PreviousRedemptionStatus = 0, ""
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
			100, StatusPendingReview, []reasonSummary{byA}},
		{"linked account redeemed, cookie only", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedB},
			LinkedRedemptions: []models.Redemption{redemption(accountB, promotion, StatusApproved)}},
			80, StatusPendingReview, []reasonSummary{byB}},
		{"linked account redeemed, local storage only", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedC},
			LinkedRedemptions: []models.Redemption{redemption(accountC, promotion, StatusApproved)}},
			80, StatusPendingReview, []reasonSummary{{ReasonLinkedAccountPreviousRedemption, accountC, 1}}},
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
			90, StatusPendingReview, []reasonSummary{{ReasonLinkedAccountPendingReview, accountA, 2}}},
		{"denied redemptions only", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusDenied)}},
			0, StatusApproved, []reasonSummary{}},
		{"redemption of a non-linked account", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA},
			LinkedRedemptions: []models.Redemption{redemption(accountB, promotion, StatusApproved)}},
			0, StatusApproved, []reasonSummary{}},
		{"maximum of individual scores, never summed", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, linkedB},
			LinkedRedemptions: []models.Redemption{
				redemption(accountB, promotion, StatusApproved),
				redemption(accountA, promotion, StatusApproved),
			}},
			100, StatusPendingReview, []reasonSummary{byA, byB}},
		{"two single-signal accounts stay at 80", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedB, linkedC},
			LinkedRedemptions: []models.Redemption{
				redemption(accountB, promotion, StatusApproved),
				redemption(accountC, promotion, StatusApproved),
			}},
			80, StatusPendingReview, []reasonSummary{byB, {ReasonLinkedAccountPreviousRedemption, accountC, 1}}},
		{"duplicate redemption", RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true},
			0, StatusDenied, []reasonSummary{duplicate}},
		{"duplicate redemption with abuse evidence", RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true,
			LinkedAccounts:    []LinkedAccount{linkedA, linkedB},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}},
			100, StatusDenied, []reasonSummary{duplicate, byA}},
		{"indirect account without redemption", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD}},
			0, StatusApproved, []reasonSummary{}},
		{"indirect account redeemed: 50 and approved", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{redemption(accountD, promotion, StatusApproved)}},
			IndirectLinkScore, StatusApproved, []reasonSummary{byD}},
		// Intentional change: the indirect pending review now adds 50 * 0.9.
		{"indirect pending, denied or other promotion redemptions", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{
				redemption(accountD, promotion, StatusPendingReview),
				redemption(accountD, promotion, StatusDenied),
				redemption(accountD, otherPromotion, StatusApproved),
			}},
			45, StatusApproved, []reasonSummary{{ReasonIndirectLinkedAccountPendingReview, accountD, 0}}},
		{"indirect denied or other promotion redemptions", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{
				redemption(accountD, promotion, StatusDenied),
				redemption(accountD, otherPromotion, StatusApproved),
			}},
			0, StatusApproved, []reasonSummary{}},
		{"several indirect accounts redeemed stay at 50", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD, indirectE},
			LinkedRedemptions: []models.Redemption{
				redemption(accountE, promotion, StatusApproved),
				redemption(accountD, promotion, StatusApproved),
			}},
			IndirectLinkScore, StatusApproved, []reasonSummary{byD, byE}},
		{"direct and indirect redeemed: maximum, direct scoring unchanged", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{
				redemption(accountD, promotion, StatusApproved),
				redemption(accountA, promotion, StatusApproved),
			}},
			100, StatusPendingReview, []reasonSummary{byA, byD}},
		{"single-signal direct and indirect redeemed: 80", RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{linkedB, indirect(linkedB, accountD, both...)},
			LinkedRedemptions: []models.Redemption{
				redemption(accountB, promotion, StatusApproved),
				redemption(accountD, promotion, StatusApproved),
			}},
			80, StatusPendingReview, []reasonSummary{byB, byD}},
		{"duplicate redemption with indirect evidence", RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true,
			LinkedAccounts:    []LinkedAccount{linkedA, indirectD},
			LinkedRedemptions: []models.Redemption{redemption(accountD, promotion, StatusApproved)}},
			IndirectLinkScore, StatusDenied, []reasonSummary{duplicate, byD}},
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
// the promotion must not be combined into a score of 100.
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
	if result.RiskScore != 80 || result.Status != StatusPendingReview || len(result.Reasons) != 2 {
		t.Fatalf("got %+v", result)
	}
}

// Serialized linked accounts: current -> A directly, current -> A -> B
// indirectly, both signals on every step.
var (
	directJSON = `{"accountId":"` + accountA.String() + `","correlationType":"direct","depth":1,` +
		`"matchingSignals":["device_cookie_id","local_storage_id"],` +
		`"path":["` + current.String() + `","` + accountA.String() + `"],"correlationScore":100,`
	indirectPathJSON = `"path":["` + current.String() + `","` + accountA.String() + `","` + accountB.String() + `"],` +
		`"pathEvidence":[` +
		`{"fromAccountId":"` + current.String() + `","toAccountId":"` + accountA.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":100},` +
		`{"fromAccountId":"` + accountA.String() + `","toAccountId":"` + accountB.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":100}],` +
		`"pathScore":50`
	indirectJSON = `{"accountId":"` + accountB.String() + `","correlationType":"indirect","depth":2,"matchingSignals":[],` +
		indirectPathJSON + `,"correlationScore":50,`
	noRedemptionJSON = `"previousRedemptionStatus":"none","statusWeight":0,"riskContribution":0}`
)

func TestResultJSON(t *testing.T) {
	cases := []struct {
		name   string
		result Result
		want   string
	}{
		{"empty arrays, never null", AssessRedemption(RedemptionAttempt{PromotionID: promotion}),
			`{"riskScore":0,"status":"approved","reasons":[],"potentialLinkedAccounts":[]}`},
		{"linked accounts without redemptions", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts: []LinkedAccount{link(accountA, both...)}}),
			`{"riskScore":0,"status":"approved","reasons":[],"potentialLinkedAccounts":[` + directJSON + noRedemptionJSON + `]}`},
		{"linked account redeemed", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{link(accountA, both...)},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusApproved)}}),
			`{"riskScore":100,"status":"pending_review","reasons":[{"code":"linked_account_previous_redemption",` +
				`"description":"A potentially linked account has already redeemed this promotion.",` +
				`"matchedAccountId":"` + accountA.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":100,` +
				`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":100}],` +
				`"potentialLinkedAccounts":[` + directJSON + `"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":100}]}`},
		{"linked account pending review", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{link(accountA, both...)},
			LinkedRedemptions: []models.Redemption{redemption(accountA, promotion, StatusPendingReview)}}),
			`{"riskScore":90,"status":"pending_review","reasons":[{"code":"linked_account_previous_pending_review",` +
				`"description":"A potentially linked account has a previous attempt to redeem this promotion pending review (a suspicious attempt, not confirmed abuse).",` +
				`"matchedAccountId":"` + accountA.String() + `","matchingSignals":["device_cookie_id","local_storage_id"],"score":100,` +
				`"previousRedemptionStatus":"pending_review","statusWeight":0.9,"riskContribution":90}],` +
				`"potentialLinkedAccounts":[` + directJSON + `"previousRedemptionStatus":"pending_review","statusWeight":0.9,"riskContribution":90}]}`},
		{"indirect account redeemed", AssessRedemption(RedemptionAttempt{PromotionID: promotion,
			LinkedAccounts:    []LinkedAccount{link(accountA, both...), indirect(link(accountA, both...), accountB, both...)},
			LinkedRedemptions: []models.Redemption{redemption(accountB, promotion, StatusApproved)}}),
			`{"riskScore":50,"status":"approved","reasons":[{"code":"indirectly_linked_account_previous_redemption",` +
				`"description":"An indirectly linked account has already redeemed this promotion.",` +
				`"matchedAccountId":"` + accountB.String() + `","depth":2,` + indirectPathJSON + `,"score":50,` +
				`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":50}],` +
				`"potentialLinkedAccounts":[` + directJSON + noRedemptionJSON + `,` + indirectJSON +
				`"previousRedemptionStatus":"approved","statusWeight":1,"riskContribution":50}]}`},
		{"duplicate reason omits account and signals", AssessRedemption(RedemptionAttempt{PromotionID: promotion, AlreadyRedeemed: true}),
			`{"riskScore":0,"status":"denied","reasons":[{"code":"duplicate_redemption",` +
				`"description":"This account has already redeemed this promotion."}],"potentialLinkedAccounts":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := json.Marshal(tc.result)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("got  %s\nwant %s", got, tc.want)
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

func TestWeightedScore(t *testing.T) {
	cases := []struct {
		signals []Signal
		want    int
	}{
		{nil, 0},
		{cookieOnly, 80},
		{both, MaxScore},
		{[]Signal{SignalFingerprintID}, 50},
		// Storage deleted, same browser: caught.
		{[]Signal{SignalFingerprintID, SignalDeviceHash, SignalIPAddress, SignalHTTPHeaders}, MaxScore},
		// Another browser on the same device and network: not enough alone...
		{[]Signal{SignalDeviceHash, SignalIPAddress}, 45},
		// ...but caught with the same shipping address.
		{[]Signal{SignalDeviceHash, SignalShippingAddress, SignalIPAddress}, 85},
		// Email signals are scored as email evidence, not summed.
		{[]Signal{SignalDeviceCookieID, SignalCanonicalEmail}, 80},
	}
	for _, tc := range cases {
		if got := weightedScore(tc.signals); got != tc.want {
			t.Errorf("%v: got %d want %d", tc.signals, got, tc.want)
		}
	}
}
