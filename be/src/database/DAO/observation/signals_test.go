package observationDAO

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/detection"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// insert stores an observation for the account, created at the given offset
// from a fixed base time (rows of one transaction would otherwise share now()).
func insert(t *testing.T, tx *gorm.DB, accountID uuid.UUID, offset time.Duration, o models.Observation) models.Observation {
	t.Helper()
	o.AccountID, o.EventType = accountID, "login"
	o.CreatedAt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(offset)
	if err := tx.Create(&o).Error; err != nil {
		t.Fatal(err)
	}
	return o
}

func str(s string) *string { return &s }

// sameJSON reports whether two values encode the same JSON value.
func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	var x, y any
	for _, pair := range [][2]any{{a, &x}, {b, &y}} {
		data, err := json.Marshal(pair[0])
		if err != nil || json.Unmarshal(data, pair[1]) != nil {
			t.Fatalf("encode %v: %v", pair[0], err)
		}
	}
	return reflect.DeepEqual(x, y)
}

// Every signal column round-trips through the database.
func TestObservationSignalsPersistence(t *testing.T) {
	tx := testdb.Begin(t)
	account := testdb.Account(t, tx)
	address := models.Address{Street: "P.zza Duomo", Number: "1", PostalCode: "20 121", City: "Milano", Country: "IT"}
	normalized := detection.NormalizeAddress(address)
	device, local := uuid.New(), uuid.New()
	want := models.Observation{
		AccountID: account.ID, EventType: "redeem", DeviceCookieID: &device, LocalStorageID: &local,
		FingerprintID: str("0123456789abcdef0123456789abcdef"), FingerprintVersion: str("5.3.0"),
		FingerprintComponents: map[string]json.RawMessage{"screenResolution": json.RawMessage(`[1512,982]`), "timezone": json.RawMessage(`"Europe/Rome"`)},
		DeviceHash:            str("ab12"), IPAddress: str("203.0.113.7"), UserAgent: str("Chrome"), AcceptLanguage: str("it-IT"),
		Address: &address, NormalizedAddress: &normalized,
	}
	if err := CreateObservation(tx, &want); err != nil {
		t.Fatal(err)
	}
	var got models.Observation
	if err := tx.First(&got, "id = ?", want.ID).Error; err != nil {
		t.Fatal(err)
	}
	// jsonb normalizes whitespace: compare the components as JSON values.
	if !sameJSON(t, got.FingerprintComponents, want.FingerprintComponents) {
		t.Fatalf("components %s, want %s", got.FingerprintComponents, want.FingerprintComponents)
	}
	got.CreatedAt, want.CreatedAt = time.Time{}, time.Time{}
	got.FingerprintComponents, want.FingerprintComponents = nil, nil
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

// Retrieval by visitor ID requires the same FingerprintJS version, like the
// engine's matcher; retrieval by device hash ignores the version.
func TestGetMatchingObservationsFingerprint(t *testing.T) {
	tx := testdb.Begin(t)
	a, b, c, d := testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx), testdb.Account(t, tx)
	visitor, hash := uuid.NewString()[:32], uuid.NewString()

	sameVersion := insert(t, tx, a.ID, 0, models.Observation{FingerprintID: &visitor, FingerprintVersion: str("5.3.0")})
	otherVersion := insert(t, tx, b.ID, 0, models.Observation{FingerprintID: &visitor, FingerprintVersion: str("5.4.0")})
	noVersion := insert(t, tx, c.ID, 0, models.Observation{FingerprintID: &visitor})
	byHash := insert(t, tx, d.ID, 0, models.Observation{FingerprintVersion: str("4.6.2"), DeviceHash: &hash})

	current := models.Observation{AccountID: uuid.New(), FingerprintID: &visitor, FingerprintVersion: str("5.3.0"), DeviceHash: &hash}
	observations, truncated, err := GetMatchingObservations(tx, current, unlimited)
	if err != nil {
		t.Fatal(err)
	}
	got := ids(observations)
	if len(got) != 2 || !got[sameVersion.ID] || !got[byHash.ID] || got[otherVersion.ID] || got[noVersion.ID] || len(truncated) != 0 {
		t.Fatalf("unexpected observations %+v truncated %v", observations, truncated)
	}

	// The engine links exactly the retrieved accounts, with the same rule.
	all := []models.Observation{sameVersion, otherVersion, noVersion, byHash}
	linked := detection.FindLinkedAccounts(current, all)
	retrieved := map[uuid.UUID]bool{}
	for _, o := range observations {
		retrieved[o.AccountID] = true
	}
	if len(linked) != len(retrieved) {
		t.Fatalf("engine linked %+v, retrieval returned %v", linked, retrieved)
	}
	for _, account := range linked {
		if !retrieved[account.AccountID] {
			t.Fatalf("engine linked %s, not retrieved", account.AccountID)
		}
	}

	// Without a version the visitor ID is not searched at all.
	current.FingerprintVersion, current.DeviceHash = nil, nil
	if observations, _, err := GetMatchingObservations(nil, current, unlimited); err != nil || len(observations) != 0 {
		t.Fatalf("got %+v err=%v", observations, err)
	}
}

// Shipping address candidates share country and postal code; incomplete
// addresses are not searched.
func TestGetMatchingObservationsAddress(t *testing.T) {
	tx := testdb.Begin(t)
	a, b := testdb.Account(t, tx), testdb.Account(t, tx)
	postal := uuid.NewString()[:8]
	address := func(street, country string) *models.Address {
		n := detection.NormalizeAddress(models.Address{Street: street, Number: "1", PostalCode: postal, City: "Milano", Country: country})
		return &n
	}
	samePostal := insert(t, tx, a.ID, 0, models.Observation{NormalizedAddress: address("Via Roma", "IT")})
	insert(t, tx, b.ID, 0, models.Observation{NormalizedAddress: address("Via Roma", "CH")})

	observations, _, err := GetMatchingObservations(tx, models.Observation{NormalizedAddress: address("Via Padova", "IT")}, unlimited)
	if err != nil || len(observations) != 1 || observations[0].ID != samePostal.ID {
		t.Fatalf("got %+v err=%v", observations, err)
	}

	incomplete := address("Via Roma", "IT")
	incomplete.Country = ""
	if observations, _, err := GetMatchingObservations(nil, models.Observation{NormalizedAddress: incomplete}, unlimited); err != nil || len(observations) != 0 {
		t.Fatalf("incomplete address searched: %+v err=%v", observations, err)
	}
}

// Each tier keeps its newest rows up to its own limit and reports reaching
// it; an observation matching several tiers counts once, in the strongest.
// Weak matches never crowd out persistent identifier matches.
func TestGetMatchingObservationsLimits(t *testing.T) {
	tx := testdb.Begin(t)
	device, hash, postal := uuid.New(), uuid.NewString(), uuid.NewString()[:8]
	normalized := detection.NormalizeAddress(models.Address{Street: "Via Roma", Number: "1", PostalCode: postal, City: "Milano", Country: "IT"})

	// Oldest first: a cookie match that also has the visitor ID and the hash
	// (it must count once, in the identifier tier), then 4 hash-only matches
	// and 3 address-only matches, one minute apart.
	visitor, version := uuid.NewString()[:32], "5.3.0"
	strong := insert(t, tx, testdb.Account(t, tx).ID, 0, models.Observation{DeviceCookieID: &device, FingerprintID: &visitor,
		FingerprintVersion: &version, DeviceHash: &hash, NormalizedAddress: &normalized})
	var weak, addresses []models.Observation
	for i := range 4 {
		weak = append(weak, insert(t, tx, testdb.Account(t, tx).ID, time.Duration(i+1)*time.Minute, models.Observation{DeviceHash: &hash}))
	}
	for i := range 3 {
		addresses = append(addresses, insert(t, tx, testdb.Account(t, tx).ID, time.Duration(i+10)*time.Minute, models.Observation{NormalizedAddress: &normalized}))
	}
	current := models.Observation{DeviceCookieID: &device, FingerprintID: &visitor, FingerprintVersion: &version,
		DeviceHash: &hash, NormalizedAddress: &normalized}

	cases := []struct {
		name      string
		limits    MatchLimits
		want      []uuid.UUID
		truncated []string
	}{
		{"within limits", MatchLimits{10, 10, 10},
			[]uuid.UUID{strong.ID, weak[3].ID, weak[2].ID, weak[1].ID, weak[0].ID, addresses[2].ID, addresses[1].ID, addresses[0].ID}, []string{}},
		{"exact limits are not truncation", MatchLimits{1, 4, 3},
			[]uuid.UUID{strong.ID, weak[3].ID, weak[2].ID, weak[1].ID, weak[0].ID, addresses[2].ID, addresses[1].ID, addresses[0].ID}, []string{}},
		{"weak tiers truncated, newest kept", MatchLimits{1, 2, 1},
			[]uuid.UUID{strong.ID, weak[3].ID, weak[2].ID, addresses[2].ID}, []string{TierFingerprint, TierAddress}},
		{"strong match survives a full weak budget", MatchLimits{1, 0, 0},
			[]uuid.UUID{strong.ID}, []string{TierFingerprint, TierAddress}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observations, truncated, err := GetMatchingObservations(tx, current, tc.limits)
			if err != nil {
				t.Fatal(err)
			}
			got := []uuid.UUID{}
			for _, o := range observations {
				got = append(got, o.ID)
			}
			if !reflect.DeepEqual(got, tc.want) || !reflect.DeepEqual(truncated, tc.truncated) {
				t.Fatalf("got %v truncated %v\nwant %v truncated %v", got, truncated, tc.want, tc.truncated)
			}
			// Deterministic: the same query returns the same rows.
			again, _, _ := GetMatchingObservations(tx, current, tc.limits)
			if !reflect.DeepEqual(ids(again), ids(observations)) {
				t.Fatal("non-deterministic retrieval")
			}
		})
	}
}

// The graph batch queries return the newest rows up to the limit and report it.
func TestBatchQueryLimits(t *testing.T) {
	tx := testdb.Begin(t)
	account := testdb.Account(t, tx)
	device := uuid.New()
	var rows []models.Observation
	for i := range 3 {
		rows = append(rows, insert(t, tx, account.ID, time.Duration(i)*time.Minute, models.Observation{DeviceCookieID: &device}))
	}

	byAccount, truncated, err := GetObservationsByAccountIDs(tx, []uuid.UUID{account.ID}, 2)
	if err != nil || !truncated || len(byAccount) != 2 || byAccount[0].ID != rows[2].ID || byAccount[1].ID != rows[1].ID {
		t.Fatalf("by account: %+v truncated=%v err=%v", byAccount, truncated, err)
	}
	byIdentifier, truncated, err := GetObservationsByIdentifiers(tx, []uuid.UUID{device}, nil, 2)
	if err != nil || !truncated || len(byIdentifier) != 2 || byIdentifier[0].ID != rows[2].ID {
		t.Fatalf("by identifier: %+v truncated=%v err=%v", byIdentifier, truncated, err)
	}
	if _, truncated, err := GetObservationsByIdentifiers(tx, []uuid.UUID{device}, nil, 3); err != nil || truncated {
		t.Fatalf("exact limit reported as truncated (err=%v)", err)
	}
}
