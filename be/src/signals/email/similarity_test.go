package email

import (
	"reflect"
	"testing"
)

// features extracts the features of an address or fails the test.
func features(t *testing.T, address string) Features {
	t.Helper()
	f, err := Extract(address)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestLevenshtein(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "", 3},
		{"", "abc", 3},
		{"marcorossi", "marcorossi", 0},
		{"marcorossi", "marcorossii", 1},
		{"kitten", "sitting", 3},
		{"marcorossi1969", "marcorossi69", 2},
		// Unicode characters count once, not per byte.
		{"müller", "muller", 1},
		{"josé", "jose", 1},
	}
	for _, tc := range cases {
		if got := Levenshtein(tc.a, tc.b); got != tc.want {
			t.Errorf("Levenshtein(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestSimilarity(t *testing.T) {
	cases := []struct {
		a, b string
		want float64
	}{
		{"marcorossi", "marcorossi", 1},
		{"marcorossi", "marcorossii", 0.909}, // 1 - 1/11
		{"marcorossi1969", "marcorossi69", 0.857},
		{"abc", "xyz", 0},
		{"müller", "muller", 0.833},
	}
	for _, tc := range cases {
		got := Similarity(tc.a, tc.b)
		if got == nil || *got != tc.want {
			t.Errorf("Similarity(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
	// Missing strings are never evidence.
	for _, pair := range [][2]string{{"", ""}, {"abc", ""}, {"", "abc"}} {
		if got := Similarity(pair[0], pair[1]); got != nil {
			t.Errorf("Similarity(%q, %q) = %v, want nil", pair[0], pair[1], *got)
		}
	}
}

func TestNumericCompatible(t *testing.T) {
	cases := []struct {
		a, b []string
		want bool
	}{
		{[]string{"1969"}, []string{"1969"}, true},
		{[]string{"1969"}, []string{"69"}, true},
		{[]string{"69"}, []string{"1969"}, true},
		{[]string{"2007"}, []string{"07"}, true},
		{[]string{"07"}, []string{"7"}, false},    // single digits ignored
		{[]string{"7"}, []string{"7"}, false},     // single digits ignored
		{[]string{"1969"}, []string{"19"}, false}, // prefix, not suffix
		{[]string{"1969"}, []string{"1968"}, false},
		{[]string{"12345"}, []string{"45"}, false}, // only four-digit tokens
		{[]string{"007"}, []string{"07"}, false},
		{[]string{"12", "1969"}, []string{"69"}, true},
		{[]string{}, []string{"69"}, false},
		{nil, nil, false},
	}
	for _, tc := range cases {
		if got := NumericCompatible(tc.a, tc.b); got != tc.want {
			t.Errorf("NumericCompatible(%v, %v) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		name, a, b string
		want       []string
	}{
		// End-to-end scenarios of the specification.
		{"A gmail dots", "mar.co@gmail.com", "marco@gmail.com", []string{SignalCanonicalEmail}},
		{"B gmail plus", "marco+first@gmail.com", "marco+second@gmail.com", []string{SignalCanonicalEmail}},
		{"C googlemail", "marco@gmail.com", "marco@googlemail.com", []string{SignalCanonicalEmail}},
		{"D outlook plus", "marco.rossi+1@outlook.com", "marco.rossi+2@outlook.com",
			[]string{SignalCanonicalEmail, SignalHandle, SignalStem, SignalToken}},
		{"E cross-provider handle", "marcorossi69@gmail.com", "marcorossi69@outlook.com",
			[]string{SignalHandle, SignalStem, SignalNumeric}},
		{"F stem and numbers", "marco.rossi1969@gmail.com", "marco.rossi69@outlook.com",
			[]string{SignalStem, SignalToken, SignalNumeric, SignalHandleSimilarity}},
		{"G token order", "marco.rossi@gmail.com", "rossi.marco@yahoo.com", []string{SignalToken}},
		{"H fuzzy", "marcorossi@gmail.com", "marcorossii@outlook.com",
			[]string{SignalHandleSimilarity, SignalStemSimilarity}},
		{"I unrelated", "giulia.verdi@gmail.com", "tommaso.neri@outlook.com", []string{}},
		{"K generic handle", "info@company-a.com", "info@company-b.com", []string{}},
		// Conservative cases.
		{"outlook dots are not removed", "mar.co.rossi@outlook.com", "marcorossi@outlook.com",
			[]string{SignalHandle, SignalStem}},
		{"short handle", "marco@yahoo.com", "marco@outlook.com", []string{}},
		{"short fuzzy", "marco@yahoo.com", "marci@outlook.com", []string{}},
		{"generic with digits", "info2024@a.com", "info2024@b.com", []string{}},
		{"generic long handle", "support@a.com", "support@b.com", []string{}},
		{"numbers only", "123456@gmail.com", "123456@outlook.com", []string{}},
		{"numbers without alphabetic evidence", "giulia1969@gmail.com", "tommaso1969@gmail.com", []string{}},
		{"same domain alone", "giulia.verdi@company.com", "tommaso.neri@company.com", []string{}},
		{"disposable providers alone", "giulia.verdi@mailinator.com", "tommaso.neri@yopmail.com", []string{}},
		{"incompatible numbers", "marco.rossi1985@gmail.com", "marco.rossi1969@outlook.com",
			[]string{SignalStem, SignalToken, SignalHandleSimilarity}},
		{"canonical match with a short handle", "a+x@gmail.com", "a+y@gmail.com", []string{SignalCanonicalEmail}},
		{"short stem with long digits", "jd1985@gmail.com", "jd1985@outlook.com", []string{}},
		{"short stem, similar digits", "e2e-a-b-202611302253@argus.test", "e2e-a-c-202611302253@argus.test", []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Compare(features(t, tc.a), features(t, tc.b))
			if !reflect.DeepEqual(got.Signals, tc.want) {
				t.Fatalf("signals %v, want %v (handle %v, stem %v)", got.Signals, tc.want, deref(got.HandleSimilarity), deref(got.StemSimilarity))
			}
			// Comparison is symmetric.
			if back := Compare(features(t, tc.b), features(t, tc.a)); !reflect.DeepEqual(back, got) {
				t.Fatalf("not symmetric: %+v vs %+v", back, got)
			}
		})
	}
}

func TestCompareSimilarityValues(t *testing.T) {
	got := Compare(features(t, "marcorossi@gmail.com"), features(t, "marcorossii@outlook.com"))
	if deref(got.HandleSimilarity) != 0.909 || deref(got.StemSimilarity) != 0.909 {
		t.Fatalf("got %+v", got)
	}
	// Missing features: no similarity value, no signal.
	got = Compare(features(t, "123456@gmail.com"), features(t, "654321@gmail.com"))
	if got.StemSimilarity != nil || len(got.Signals) != 0 {
		t.Fatalf("got %+v", got)
	}
	got = Compare(features(t, "._-@a.com"), features(t, "._-@b.com"))
	if got.HandleSimilarity != nil || got.StemSimilarity != nil || len(got.Signals) != 0 {
		t.Fatalf("empty features matched: %+v", got)
	}
}

func TestComparisonHas(t *testing.T) {
	c := Comparison{Signals: []string{SignalStem}}
	if !c.Has(SignalStem) || c.Has(SignalHandle) {
		t.Fatal("Has")
	}
}

// deref returns the similarity, or -1 when missing.
func deref(s *float64) float64 {
	if s == nil {
		return -1
	}
	return *s
}
