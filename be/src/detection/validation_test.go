package detection

import (
	"reflect"
	"testing"

	"argus_be/src/database/models"
)

// Visitor IDs match only between identical, known FingerprintJS versions.
// The device hash is version-independent (its scheme is versioned instead).
func TestFingerprintVersionCompatibility(t *testing.T) {
	str := func(s string) *string { return &s }
	cases := []struct {
		name             string
		current, history *string
		want             []Signal
	}{
		{"same version", str("5.3.0"), str("5.3.0"), []Signal{SignalFingerprintID, SignalDeviceHash}},
		{"different patch", str("5.3.0"), str("5.3.1"), []Signal{SignalDeviceHash}},
		{"different minor", str("5.3.0"), str("5.4.0"), []Signal{SignalDeviceHash}},
		{"different major", str("5.3.0"), str("4.6.2"), []Signal{SignalDeviceHash}},
		{"historical version missing", str("5.3.0"), nil, []Signal{SignalDeviceHash}},
		{"current version missing", nil, str("5.3.0"), []Signal{SignalDeviceHash}},
		{"both missing", nil, nil, []Signal{SignalDeviceHash}},
		{"both empty", str(""), str(""), []Signal{SignalDeviceHash}},
	}
	for _, tc := range cases {
		currentObs := models.Observation{AccountID: current, FingerprintID: str("fp"), FingerprintVersion: tc.current, DeviceHash: str("hash")}
		past := models.Observation{AccountID: accountA, FingerprintID: str("fp"), FingerprintVersion: tc.history, DeviceHash: str("hash")}
		got := FindLinkedAccounts(currentObs, []models.Observation{past})
		if want := []LinkedAccount{link(accountA, tc.want...)}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v want %+v", tc.name, got, want)
		}
	}

	// Without a device hash, an incompatible visitor ID creates no link at all.
	currentObs := models.Observation{AccountID: current, FingerprintID: str("fp"), FingerprintVersion: str("5.3.0")}
	past := models.Observation{AccountID: accountA, FingerprintID: str("fp"), FingerprintVersion: str("4.6.2")}
	if got := FindLinkedAccounts(currentObs, []models.Observation{past}); len(got) != 0 {
		t.Fatalf("incompatible visitor ID linked: %+v", got)
	}
}

// Missing device hashes (insufficient components) never match each other.
func TestMissingDeviceHashNeverMatches(t *testing.T) {
	empty := ""
	currentObs := models.Observation{AccountID: current, DeviceHash: nil}
	history := []models.Observation{{AccountID: accountA, DeviceHash: nil}, {AccountID: accountB, DeviceHash: &empty}}
	if got := FindLinkedAccounts(currentObs, history); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestCompleteAddress(t *testing.T) {
	valid := models.Address{Street: "Via Roma", Number: "12", PostalCode: "20133", City: "Milano", Country: "IT"}
	cases := []struct {
		name   string
		change func(*models.Address)
		want   bool
	}{
		{"valid", func(a *models.Address) {}, true},
		{"whitespace-only street", func(a *models.Address) { a.Street = "   \t" }, false},
		{"punctuation-only street", func(a *models.Address) { a.Street = ".,;-/" }, false},
		{"punctuation-only number", func(a *models.Address) { a.Number = "-" }, false},
		{"punctuation-only postal code", func(a *models.Address) { a.PostalCode = " - " }, false},
		{"whitespace-only city", func(a *models.Address) { a.City = "  " }, false},
		{"empty country", func(a *models.Address) { a.Country = "" }, false},
		{"accents and separators only removed", func(a *models.Address) { a.Street, a.Number = "Vìa Ròma", "12/A" }, true},
	}
	for _, tc := range cases {
		a := valid
		tc.change(&a)
		normalized := NormalizeAddress(a)
		if got := CompleteAddress(&normalized); got != tc.want {
			t.Errorf("%s: got %v want %v (normalized %+v)", tc.name, got, tc.want, normalized)
		}
	}
	if CompleteAddress(nil) {
		t.Fatal("nil address is complete")
	}
}

// Addresses with empty normalized fields (stored before the validation after
// normalization) never produce shipping address evidence.
func TestEmptyNormalizedAddressNeverMatches(t *testing.T) {
	complete := NormalizeAddress(models.Address{Street: "Via Roma", Number: "12", PostalCode: "20133", City: "Milano", Country: "IT"})
	noCountry := complete
	noCountry.Country = ""
	noStreet := complete
	noStreet.Street = ""
	cases := []struct {
		name string
		a, b models.Address
	}{
		{"both without country", noCountry, noCountry},
		{"historical without country", complete, noCountry},
		{"both without street", noStreet, noStreet},
		{"all fields empty", models.Address{}, models.Address{}},
	}
	for _, tc := range cases {
		if sameAddress(&tc.a, &tc.b) {
			t.Errorf("%s: matched", tc.name)
		}
	}
	if !sameAddress(&complete, &complete) {
		t.Fatal("complete addresses must still match")
	}
}

// A browser batch query reaching its row limit truncates the exploration.
func TestExplorationTruncatedByObservations(t *testing.T) {
	currentObs := obs(current, "redeem", new(c2), new(l2))
	s := &store{observations: chain(), truncated: true}
	_, stats, err := ExploreLinkedAccounts(currentObs, s.matching(currentObs), EmailSeed{}, s.lookup())
	if err != nil {
		t.Fatal(err)
	}
	if !stats.Truncated || stats.TruncatedBy != TruncatedByObservations {
		t.Fatalf("stats %+v", stats)
	}
}

// Persistent identifiers have the largest retrieval budget; every limit is
// positive.
func TestRetrievalLimits(t *testing.T) {
	if MaxIdentifierObservations <= MaxFingerprintObservations || MaxIdentifierObservations <= MaxAddressObservations ||
		MaxFingerprintObservations <= 0 || MaxAddressObservations <= 0 || MaxGraphObservations <= 0 {
		t.Fatalf("unexpected limits %d %d %d %d", MaxIdentifierObservations, MaxFingerprintObservations, MaxAddressObservations, MaxGraphObservations)
	}
}
