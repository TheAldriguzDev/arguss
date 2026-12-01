package observationDAO

import (
	"testing"

	"argus_be/src/database/models"
	"argus_be/src/database/testdb"

	"github.com/google/uuid"
)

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
			observations, err := GetMatchingObservations(tx, models.Observation{DeviceCookieID: &tc.device, LocalStorageID: &tc.local})
			if err != nil {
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

// Nil identifiers are never evidence: no query is run (a nil tx would panic).
func TestGetMatchingObservationsNilIdentifiers(t *testing.T) {
	observations, err := GetMatchingObservations(nil, models.Observation{DeviceCookieID: new(uuid.Nil), LocalStorageID: new(uuid.Nil)})
	if err != nil || observations == nil || len(observations) != 0 {
		t.Fatalf("got %#v err=%v, want empty slice", observations, err)
	}
}
