package detection

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Browser identifiers of the graph tests (cN = device cookie, lN = local storage).
var (
	c1, l1, c2, l2, c3, l3, c4, l4 = id(110), id(111), id(120), id(121), id(130), id(131), id(140), id(141)
	// Used as a local storage ID by one account and as a cookie by another.
	shared = id(150)
)

// store is an in-memory observations table implementing GraphLookup. Like
// the database it does not drop nil UUIDs: the engine must never send them.
type store struct {
	observations []models.Observation
	queries      int
	err          error
	truncated    bool // reported by both browser queries (row limit reached)
}

// lookup returns the GraphLookup backed by the store.
func (s *store) lookup() GraphLookup {
	return GraphLookup{
		ObservationsByAccounts: func(accountIDs []uuid.UUID) ([]models.Observation, bool, error) {
			s.queries++
			return s.filter(func(o models.Observation) bool { return slices.Contains(accountIDs, o.AccountID) }), s.truncated, s.err
		},
		ObservationsByIdentifiers: func(devices, locals []uuid.UUID) ([]models.Observation, bool, error) {
			s.queries++
			return s.filter(func(o models.Observation) bool { return in(o.DeviceCookieID, devices) || in(o.LocalStorageID, locals) }), s.truncated, s.err
		},
	}
}

// matching returns the direct history, like GetMatchingObservations.
func (s *store) matching(current models.Observation) []models.Observation {
	return s.filter(func(o models.Observation) bool {
		return same(current.DeviceCookieID, o.DeviceCookieID) || same(current.LocalStorageID, o.LocalStorageID)
	})
}

// filter returns the observations satisfying keep.
func (s *store) filter(keep func(models.Observation) bool) []models.Observation {
	found := []models.Observation{}
	for _, o := range s.observations {
		if keep(o) {
			found = append(found, o)
		}
	}
	return found
}

// in reports whether the identifier is present and one of ids.
func in(id *uuid.UUID, ids []uuid.UUID) bool {
	return id != nil && slices.Contains(ids, *id)
}

// indirect builds an expected indirect account reached from parent through
// a step with the given signals.
func indirect(parent LinkedAccount, accountID uuid.UUID, signals ...Signal) LinkedAccount {
	evidence := parent.PathEvidence
	if parent.CorrelationType != CorrelationIndirect {
		first := parent.MatchingSignals
		if parent.CorrelationType == CorrelationEmail {
			first = []Signal{SignalCanonicalEmail}
		}
		evidence = []PathStep{newStep(current, parent.AccountID, first)}
	}
	evidence = append(slices.Clone(evidence), newStep(parent.AccountID, accountID, signals))
	return LinkedAccount{
		AccountID:       accountID,
		CorrelationType: CorrelationIndirect,
		Depth:           parent.Depth + 1,
		MatchingSignals: []Signal{},
		Path:            append(slices.Clone(parent.Path), accountID),
		PathEvidence:    evidence,
		PathScore:       roundScore(pathScore(evidence)),
	}
}

// chain links current-A-B-D-E, one cookie per edge.
func chain() []models.Observation {
	return []models.Observation{
		obs(accountA, "signup", new(c2), new(l2)),
		obs(accountA, "login", new(c1), nil),
		obs(accountB, "signup", new(c1), nil),
		obs(accountB, "login", new(c3), nil),
		obs(accountD, "signup", new(c3), nil),
		obs(accountD, "login", new(c4), nil),
		obs(accountE, "signup", new(c4), nil),
	}
}

func TestExploreLinkedAccounts(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	directA := link(accountA, both...)
	small := func(change func(*limits)) limits { l := defaultLimits; change(&l); return l }

	cases := []struct {
		name         string
		current      models.Observation
		observations []models.Observation
		limits       limits
		want         []LinkedAccount
		wantStats    Exploration
	}{
		{"no linked accounts: no query", currentObs, []models.Observation{
			obs(accountB, "signup", new(c1), new(l1)),
		}, defaultLimits, []LinkedAccount{}, Exploration{}},
		{"direct only: nothing new to look up", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c2), nil),
		}, defaultLimits, []LinkedAccount{directA}, Exploration{Queries: 1}},
		{"indirect through one intermediate account", currentObs, []models.Observation{
			obs(accountA, "signup", new(c1), new(l1)),
			obs(accountA, "login", new(c2), new(l2)),
			obs(accountB, "signup", new(c1), new(l1)),
		}, defaultLimits, []LinkedAccount{directA, indirect(directA, accountB, both...)},
			Exploration{Queries: 2, IdentifierLookups: 2}},
		{"multiple indirect accounts, sorted", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c1), new(l1)),
			obs(accountD, "signup", new(c4), new(l1)),
			obs(accountB, "redeem", new(c1), new(l3)),
		}, defaultLimits, []LinkedAccount{directA, indirect(directA, accountB, cookieOnly...), indirect(directA, accountD, localOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 2}},
		{"multiple paths: one shortest path through the smallest intermediate", currentObs, []models.Observation{
			obs(accountD, "signup", new(c2), new(l2)),
			obs(accountD, "login", nil, new(l1)),
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c1), nil),
			obs(accountB, "signup", new(c1), new(l1)),
		}, defaultLimits, []LinkedAccount{directA, link(accountD, both...), indirect(directA, accountB, cookieOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 2}},
		{"direct correlation takes precedence over indirect", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c1), new(l1)),
			obs(accountB, "signup", new(c1), new(l1)),
			obs(accountB, "login", new(c2), new(l4)),
		}, defaultLimits, []LinkedAccount{directA, link(accountB, cookieOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 3}}, // c1, l1 (A) and l4 (B)
		{"cycle A-B-D-A terminates without duplicates", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c1), new(l1)),
			obs(accountB, "signup", new(c1), nil),
			obs(accountB, "login", new(c3), nil),
			obs(accountD, "signup", new(c3), nil),
			obs(accountD, "login", nil, new(l1)),
		}, small(func(l *limits) { l.depth, l.queries = 10, 100 }),
			[]LinkedAccount{directA, indirect(directA, accountB, cookieOnly...), indirect(directA, accountD, localOnly...)},
			Exploration{Queries: 4, IdentifierLookups: 3}},
		{"cycle back to the current account", currentObs, []models.Observation{
			obs(current, "signup", new(c1), new(l3)),
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c1), nil),
		}, defaultLimits, []LinkedAccount{directA}, Exploration{Queries: 2, IdentifierLookups: 1}},
		{"missing and nil identifiers never link", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", nil, nil),
			obs(accountA, "login", new(uuid.Nil), new(uuid.Nil)),
			obs(accountB, "signup", nil, nil),
			obs(accountB, "signup", new(uuid.Nil), new(uuid.Nil)),
		}, defaultLimits, []LinkedAccount{directA}, Exploration{Queries: 1}},
		{"current observation without identifiers", obs(current, "redeem", new(uuid.Nil), nil), []models.Observation{
			obs(accountA, "signup", new(uuid.Nil), nil),
			obs(accountA, "signup", nil, nil),
		}, defaultLimits, []LinkedAccount{}, Exploration{}},
		{"cookie and local storage IDs are never confused", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", nil, new(shared)),
			obs(accountB, "signup", new(shared), nil),
		}, defaultLimits, []LinkedAccount{directA}, Exploration{Queries: 2, IdentifierLookups: 1}},
		{"duplicate observations add no strength or entries", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c2), new(l2)),
			obs(accountA, "login", new(c1), nil),
			obs(accountA, "login", new(c1), nil),
			obs(accountB, "signup", new(c1), nil),
			obs(accountB, "login", new(c1), nil),
			obs(accountB, "redeem", new(c1), nil),
		}, defaultLimits, []LinkedAccount{directA, indirect(directA, accountB, cookieOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 1}},
		{"maximum depth 2: deeper accounts are not explored", currentObs, chain(), defaultLimits,
			[]LinkedAccount{directA, indirect(directA, accountB, cookieOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 1}},
		{"depth 3 reaches one more level", currentObs, chain(), small(func(l *limits) { l.depth, l.queries = 3, 4 }),
			[]LinkedAccount{directA, indirect(directA, accountB, cookieOnly...),
				indirect(indirect(directA, accountB, cookieOnly...), accountD, cookieOnly...)},
			Exploration{Queries: 4, IdentifierLookups: 2}},
		{"account limit truncates indirect accounts", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c1), nil),
			obs(accountE, "signup", new(c1), nil),
			obs(accountD, "signup", new(c1), nil),
			obs(accountB, "signup", new(c1), nil),
		}, small(func(l *limits) { l.accounts = 3 }),
			[]LinkedAccount{directA, indirect(directA, accountB, cookieOnly...), indirect(directA, accountD, cookieOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 1, Truncated: true, TruncatedBy: TruncatedByLinkedAccounts}},
		{"direct accounts are never dropped by the account limit", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l1)),
			obs(accountB, "signup", new(c3), new(l2)),
			obs(accountB, "login", new(c4), nil),
			obs(accountD, "signup", new(c4), nil),
		}, small(func(l *limits) { l.accounts = 1 }),
			[]LinkedAccount{link(accountA, cookieOnly...), link(accountB, localOnly...)},
			Exploration{Truncated: true, TruncatedBy: TruncatedByLinkedAccounts}},
		{"identifier limit takes cookies first", currentObs, []models.Observation{
			obs(accountA, "signup", new(c2), new(l2)),
			obs(accountA, "login", new(c1), new(l1)),
			obs(accountB, "signup", new(c1), nil),
			obs(accountD, "signup", nil, new(l1)),
		}, small(func(l *limits) { l.identifiers = 1 }),
			[]LinkedAccount{directA, indirect(directA, accountB, cookieOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 1, Truncated: true, TruncatedBy: TruncatedByIdentifierLookups}},
		{"query limit stops before an incomplete level", currentObs, chain(), small(func(l *limits) { l.depth, l.queries = 3, 3 }),
			[]LinkedAccount{directA, indirect(directA, accountB, cookieOnly...)},
			Exploration{Queries: 2, IdentifierLookups: 1, Truncated: true, TruncatedBy: TruncatedByQueries}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &store{observations: tc.observations}
			history := s.matching(tc.current)
			got, stats, err := explore(tc.current, history, EmailSeed{}, s.lookup(), tc.limits)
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
			checkDirectUnchanged(t, got, FindLinkedAccounts(tc.current, history))
			checkPaths(t, got)
		})
	}
}

// checkDirectUnchanged verifies that the direct accounts come first and are
// exactly those of FindLinkedAccounts.
func checkDirectUnchanged(t *testing.T, got, direct []LinkedAccount) {
	t.Helper()
	if len(got) < len(direct) || !reflect.DeepEqual(got[:len(direct)], direct) {
		t.Fatalf("direct accounts changed: %+v, want prefix %+v", got, direct)
	}
}

// checkPaths verifies every path: it starts at the current account, ends at
// the linked account, has one step per depth level, each step chains to the
// next, is supported by at least one signal and has the score of its signals.
// Indirect accounts claim no signal shared with the current account; canonical
// email accounts of the first level get their signals from the merge.
func checkPaths(t *testing.T, linked []LinkedAccount) {
	t.Helper()
	seen := map[uuid.UUID]bool{}
	for _, a := range linked {
		if seen[a.AccountID] || a.AccountID == current {
			t.Fatalf("duplicate or self link %s", a.AccountID)
		}
		seen[a.AccountID] = true
		if len(a.Path) != a.Depth+1 || a.Path[0] != current || a.Path[a.Depth] != a.AccountID {
			t.Fatalf("bad path %+v", a)
		}
		if a.CorrelationType == CorrelationDirect {
			if a.Depth != 1 || a.PathEvidence != nil || len(a.MatchingSignals) == 0 {
				t.Fatalf("bad direct account %+v", a)
			}
			continue
		}
		if a.CorrelationType == CorrelationEmail {
			if a.Depth != 1 || a.PathEvidence != nil || len(a.MatchingSignals) != 0 {
				t.Fatalf("bad canonical email account %+v", a)
			}
			continue
		}
		if a.CorrelationType != CorrelationIndirect || len(a.MatchingSignals) != 0 || len(a.PathEvidence) != a.Depth {
			t.Fatalf("bad indirect account %+v", a)
		}
		for i, step := range a.PathEvidence {
			if step.FromAccountID != a.Path[i] || step.ToAccountID != a.Path[i+1] || len(step.MatchingSignals) == 0 ||
				step.Score != edgeScore(step.MatchingSignals) {
				t.Fatalf("bad step %d of %+v", i, a)
			}
		}
	}
}

// The result must not depend on the order of the stored observations.
func TestExploreLinkedAccountsDeterministic(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	observations := append(chain(),
		obs(accountF, "signup", new(c1), new(l3)),
		obs(accountC, "login", new(c4), new(l2)),
		obs(accountD, "login", nil, new(l3)),
	)
	run := func(observations []models.Observation) []LinkedAccount {
		s := &store{observations: observations}
		got, _, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), EmailSeed{}, s.lookup())
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := run(observations)

	for i := range len(observations) {
		rotated := append(slices.Clone(observations[i:]), observations[:i]...)
		slices.Reverse(rotated)
		if got := run(rotated); !reflect.DeepEqual(got, want) {
			t.Fatalf("order-dependent result:\n%+v\n%+v", got, want)
		}
	}
}

// An account linked only by a non-edge signal (here the fingerprint) is
// reported but never expanded: identical machines must not connect the
// accounts of their other browsers.
func TestExploreLinkedAccountsNonEdgeSignal(t *testing.T) {
	fingerprint, version := "0123456789abcdef0123456789abcdef", "5.3.0"
	currentObs := obs(current, "redeem", new(c2), new(l2))
	currentObs.FingerprintID, currentObs.FingerprintVersion = &fingerprint, &version
	pastA := obs(accountA, "signup", new(c1), new(l1))
	pastA.FingerprintID, pastA.FingerprintVersion = &fingerprint, &version
	s := &store{observations: []models.Observation{pastA, obs(accountB, "signup", new(c1), new(l1))}}

	got, stats, err := ExploreLinkedAccounts(currentObs, []models.Observation{pastA}, EmailSeed{}, s.lookup())
	if err != nil {
		t.Fatal(err)
	}
	want := []LinkedAccount{link(accountA, SignalFingerprintID)}
	if !reflect.DeepEqual(got, want) || stats.Queries != 0 {
		t.Fatalf("got %+v (%+v), want %+v without queries", got, stats, want)
	}
}

// Lookup failures are returned, never hidden in a partial result.
func TestExploreLinkedAccountsLookupError(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	s := &store{observations: chain(), err: errors.New("database down")}
	linked, _, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), EmailSeed{}, s.lookup())
	if err == nil || linked != nil {
		t.Fatalf("got %+v err=%v, want error", linked, err)
	}
}

func TestExplorationLimits(t *testing.T) {
	// MaxGraphQueries was 2 (browser family only); canonical email edges add
	// two batch queries per level.
	if MaxCorrelationDepth != 2 || MaxLinkedAccounts != 100 || MaxGraphQueries != 4 || MaxIdentifierLookups != 100 {
		t.Fatalf("unexpected limits %d %d %d %d", MaxCorrelationDepth, MaxLinkedAccounts, MaxGraphQueries, MaxIdentifierLookups)
	}
	// A wide graph within the default limits: 1 direct account, 150
	// indirect candidates through distinct cookies.
	currentObs := obs(current, "redeem", new(c2), new(l2))
	observations := []models.Observation{obs(accountA, "signup", new(c2), new(l2))}
	for n := range 150 {
		cookie := id(1000 + n)
		observations = append(observations, obs(accountA, "login", new(cookie), nil), obs(id(2000+n), "signup", new(cookie), nil))
	}
	s := &store{observations: observations}
	linked, stats, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), EmailSeed{}, s.lookup())
	if err != nil {
		t.Fatal(err)
	}
	want := Exploration{Queries: 2, IdentifierLookups: MaxIdentifierLookups, Truncated: true, TruncatedBy: TruncatedByIdentifierLookups}
	if stats != want || len(linked) != 1+MaxIdentifierLookups-1 {
		t.Fatalf("stats %+v, %d linked accounts", stats, len(linked))
	}
	checkPaths(t, linked)
}

// End to end through the engine: the account graph of the specification
// (A used both browsers, B redeemed from the first, C redeems from the second).
func TestGraphCorrelationScoring(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	s := &store{observations: []models.Observation{
		obs(accountA, "signup", new(c1), new(l1)),
		obs(accountA, "login", new(c2), new(l2)),
		obs(accountB, "signup", new(c1), new(l1)),
		obs(accountB, "redeem", new(c1), new(l1)),
	}}
	linked, _, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), EmailSeed{}, s.lookup())
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name        string
		redeemed    []uuid.UUID
		wantScore   int
		wantStatus  string
		wantReasons []reasonSummary
	}{
		{"no previous redemption", nil, 0, StatusApproved, []reasonSummary{}},
		// Intentional change: 0.9 * min(100, 100) = 90 (a fixed 50 before),
		// at the review threshold.
		{"indirect account redeemed", []uuid.UUID{accountB}, 90, StatusPendingReview,
			[]reasonSummary{{ReasonIndirectLinkedAccountRedemption, accountB, 0}}},
		// 97.1 + 5 * log2(1 + 0.9), capped at 100.
		{"direct and indirect accounts redeemed", []uuid.UUID{accountA, accountB}, 100, StatusPendingReview,
			[]reasonSummary{{ReasonLinkedAccountPreviousRedemption, accountA, 2}, {ReasonIndirectLinkedAccountRedemption, accountB, 0},
				{code: ReasonMultipleLinkedAccounts}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			redemptions := []models.Redemption{}
			for _, accountID := range tc.redeemed {
				redemptions = append(redemptions, redemption(accountID, promotion, StatusApproved))
			}
			result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked, LinkedRedemptions: redemptions})
			if result.RiskScore != tc.wantScore || result.Status != tc.wantStatus {
				t.Fatalf("score=%d status=%s", result.RiskScore, result.Status)
			}
			if got := summarize(result.Reasons); !reflect.DeepEqual(got, tc.wantReasons) {
				t.Fatalf("reasons %+v", got)
			}
			if !reflect.DeepEqual(withoutScores(result.PotentialLinkedAccounts), linked) {
				t.Fatalf("linked accounts not reported: %+v", result.PotentialLinkedAccounts)
			}
			if scores := correlationScores(result.PotentialLinkedAccounts); !reflect.DeepEqual(scores, []int{97, 90}) {
				t.Fatalf("correlation scores %v", scores)
			}
		})
	}

	// The indirect reason names the path and claims no shared signal.
	result := AssessRedemption(RedemptionAttempt{PromotionID: promotion, LinkedAccounts: linked,
		LinkedRedemptions: []models.Redemption{redemption(accountB, promotion, StatusApproved)}})
	reason := result.Reasons[0]
	if reason.Depth != 2 || !reflect.DeepEqual(reason.Path, []uuid.UUID{current, accountA, accountB}) || reason.MatchingSignals != nil {
		t.Fatalf("indirect reason %+v", reason)
	}
}
