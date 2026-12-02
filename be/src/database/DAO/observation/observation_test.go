package observationDAO

import (
	"testing"

	"argus_be/src/database/models"
	"argus_be/src/database/testdb"

	"github.com/google/uuid"
)

// unlimited is large enough for every test fixture.
var unlimited = MatchLimits{Identifiers: 1000, Fingerprint: 1000, Address: 1000}

// ids returns the set of observation IDs.
func ids(observations []models.Observation) map[uuid.UUID]bool {
	set := map[uuid.UUID]bool{}
	for _, o := range observations {
		set[o.ID] = true
	}
	return set
}

func TestGetObservationsByAccountID(t *testing.T) {
	tx := testdb.Begin(t)
	account, other := testdb.Account(t, tx), testdb.Account(t, tx)
	signup := testdb.Observation(t, tx, account.ID, "signup", nil, nil)
	login := testdb.Observation(t, tx, account.ID, "login", nil, nil)
	testdb.Observation(t, tx, other.ID, "login", nil, nil)

	observations, err := GetObservationsByAccountID(tx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(observations); len(got) != 2 || !got[signup.ID] || !got[login.ID] {
		t.Fatalf("unexpected observations: %+v", observations)
	}
}

func TestGetObservationsByAccountIDEmpty(t *testing.T) {
	tx := testdb.Begin(t)

	observations, err := GetObservationsByAccountID(tx, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if observations == nil || len(observations) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", observations)
	}
}

func TestGetMatchingObservations(t *testing.T) {
	tx := testdb.Begin(t)
	a, b, c := testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx)
	device, local := uuid.New(), uuid.New()
	otherDevice, otherLocal := uuid.New(), uuid.New()

	// One observation per event type, matching through different identifiers.
	deviceOnly := testdb.Observation(t, tx, a.ID, "signup", &device, &otherLocal)
	localOnly := testdb.Observation(t, tx, b.ID, "login", &otherDevice, &local)
	both := testdb.Observation(t, tx, c.ID, "redeem", &device, &local)
	// Must never match: unrelated identifiers and NULL identifiers.
	unrelated := testdb.Observation(t, tx, c.ID, "login", &otherDevice, &otherLocal)
	missing := testdb.Observation(t, tx, c.ID, "login", nil, nil)

	cases := []struct {
		name          string
		device, local uuid.UUID
		want          []uuid.UUID
	}{
		{"either identifier (OR)", device, local, []uuid.UUID{deviceOnly.ID, localOnly.ID, both.ID}},
		{"device only", device, uuid.Nil, []uuid.UUID{deviceOnly.ID, both.ID}},
		{"local only", uuid.Nil, local, []uuid.UUID{localOnly.ID, both.ID}},
		{"no match", uuid.New(), uuid.New(), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observations, truncated, err := GetMatchingObservations(tx, models.Observation{DeviceCookieID: &tc.device, LocalStorageID: &tc.local}, unlimited)
			if err != nil {
				t.Fatal(err)
			}
			got := ids(observations)
			if len(got) != len(tc.want) || len(truncated) != 0 {
				t.Fatalf("got %d observations want %d (truncated %v): %+v", len(got), len(tc.want), truncated, observations)
			}
			for _, id := range tc.want {
				if !got[id] {
					t.Fatalf("missing observation %s", id)
				}
			}
			if got[unrelated.ID] || got[missing.ID] {
				t.Fatal("unrelated or NULL observation matched")
			}
		})
	}
}

// Nil identifiers are never evidence: no query is run (a nil tx would panic).
func TestGetMatchingObservationsNilIdentifiers(t *testing.T) {
	observations, truncated, err := GetMatchingObservations(nil, models.Observation{DeviceCookieID: new(uuid.Nil), LocalStorageID: new(uuid.Nil)}, unlimited)
	if err != nil || observations == nil || len(observations) != 0 || truncated == nil || len(truncated) != 0 {
		t.Fatalf("got %#v err=%v, want empty slice", observations, err)
	}
}

func TestGetObservationsByAccountIDs(t *testing.T) {
	tx := testdb.Begin(t)
	a, b, other := testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx)
	signupA := testdb.Observation(t, tx, a.ID, "signup", nil, nil)
	loginA := testdb.Observation(t, tx, a.ID, "login", nil, nil)
	redeemB := testdb.Observation(t, tx, b.ID, "redeem", nil, nil)
	testdb.Observation(t, tx, other.ID, "signup", nil, nil)

	observations, truncated, err := GetObservationsByAccountIDs(tx, []uuid.UUID{a.ID, b.ID}, 100)
	if err != nil || truncated {
		t.Fatal(err)
	}
	if got := ids(observations); len(got) != 3 || !got[signupA.ID] || !got[loginA.ID] || !got[redeemB.ID] {
		t.Fatalf("unexpected observations: %+v", observations)
	}
}

// An empty account list runs no query (a nil tx would panic).
func TestGetObservationsByAccountIDsEmpty(t *testing.T) {
	observations, truncated, err := GetObservationsByAccountIDs(nil, nil, 100)
	if err != nil || truncated || observations == nil || len(observations) != 0 {
		t.Fatalf("got %#v err=%v, want empty slice", observations, err)
	}
}

func TestGetObservationsByIdentifiers(t *testing.T) {
	tx := testdb.Begin(t)
	a, b, c := testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx)
	device1, device2, local1, local2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	otherDevice, otherLocal := uuid.New(), uuid.New()

	byDevice1 := testdb.Observation(t, tx, a.ID, "signup", &device1, &otherLocal)
	byDevice2 := testdb.Observation(t, tx, b.ID, "login", &device2, nil)
	byLocal1 := testdb.Observation(t, tx, c.ID, "redeem", &otherDevice, &local1)
	byLocal2 := testdb.Observation(t, tx, c.ID, "login", nil, &local2)
	// Must never match: unrelated identifiers and NULL identifiers.
	unrelated := testdb.Observation(t, tx, a.ID, "login", &otherDevice, &otherLocal)
	missing := testdb.Observation(t, tx, b.ID, "login", nil, nil)

	cases := []struct {
		name            string
		devices, locals []uuid.UUID
		want            []uuid.UUID
	}{
		{"devices and locals (OR)", []uuid.UUID{device1, device2}, []uuid.UUID{local1, local2},
			[]uuid.UUID{byDevice1.ID, byDevice2.ID, byLocal1.ID, byLocal2.ID}},
		{"devices only", []uuid.UUID{device1, device2}, nil, []uuid.UUID{byDevice1.ID, byDevice2.ID}},
		{"locals only", nil, []uuid.UUID{local2}, []uuid.UUID{byLocal2.ID}},
		{"nil UUIDs are ignored", []uuid.UUID{uuid.Nil, device1}, []uuid.UUID{uuid.Nil}, []uuid.UUID{byDevice1.ID}},
		{"no match", []uuid.UUID{uuid.New()}, []uuid.UUID{uuid.New()}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observations, truncated, err := GetObservationsByIdentifiers(tx, tc.devices, tc.locals, 100)
			if err != nil || truncated {
				t.Fatal(err)
			}
			got := ids(observations)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d observations want %d: %+v", len(got), len(tc.want), observations)
			}
			for _, id := range tc.want {
				if !got[id] {
					t.Fatalf("missing observation %s", id)
				}
			}
			if got[unrelated.ID] || got[missing.ID] {
				t.Fatal("unrelated or NULL observation matched")
			}
		})
	}
}

// Only nil or no identifiers: no query is run (a nil tx would panic).
func TestGetObservationsByIdentifiersNil(t *testing.T) {
	observations, truncated, err := GetObservationsByIdentifiers(nil, []uuid.UUID{uuid.Nil}, nil, 100)
	if err != nil || truncated || observations == nil || len(observations) != 0 {
		t.Fatalf("got %#v err=%v, want empty slice", observations, err)
	}
}
