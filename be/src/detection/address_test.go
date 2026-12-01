package detection

import (
	"testing"

	"argus_be/src/database/models"
)

func TestNormalizeAddress(t *testing.T) {
	got := NormalizeAddress(models.Address{Street: "  P.zza Leonardo da Vinci, ", Number: "32/A", PostalCode: "20 133", City: "Milàno", Country: "IT"})
	want := models.Address{Street: "piazza leonardo da vinci", Number: "32a", PostalCode: "20133", City: "milano", Country: "it"}
	if got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestSameAddress(t *testing.T) {
	base := models.Address{Street: "Corso Buenos Aires", Number: "5", PostalCode: "20124", City: "Milano", Country: "IT"}
	with := func(change func(*models.Address)) *models.Address {
		a := base
		change(&a)
		a = NormalizeAddress(a)
		return &a
	}
	normalized := NormalizeAddress(base)

	cases := []struct {
		name string
		b    *models.Address
		want bool
	}{
		{"identical", with(func(a *models.Address) {}), true},
		{"abbreviation and city spelling", with(func(a *models.Address) { a.Street, a.City = "C.so Buenos Aires", "Milan" }), true},
		{"typo", with(func(a *models.Address) { a.Street = "Corso Buenos Aries" }), true},
		{"different street", with(func(a *models.Address) { a.Street = "Via Padova" }), false},
		{"different number", with(func(a *models.Address) { a.Number = "7" }), false},
		{"different postal code", with(func(a *models.Address) { a.PostalCode = "20129" }), false},
		{"different country", with(func(a *models.Address) { a.Country = "CH" }), false},
		{"missing", nil, false},
	}
	for _, tc := range cases {
		if got := sameAddress(&normalized, tc.b); got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}
