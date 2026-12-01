package email

import (
	"errors"
	"testing"
)

func TestCanonicalEmail(t *testing.T) {
	cases := []struct{ in, want string }{
		// Examples of the specification.
		{"mar.co+shopping@gmail.com", "marco@gmail.com"},
		{"mar.co+test@googlemail.com", "marco@gmail.com"},
		{"marco+shopping@outlook.com", "marco@outlook.com"},
		{"mar.co@outlook.com", "mar.co@outlook.com"},
		{"marco+shopping@proton.me", "marco@proton.me"},
		{"marco+shopping@company.com", "marco+shopping@company.com"},
		// Gmail: dots and plus suffix, googlemail is gmail.
		{"m.a.r.c.o@gmail.com", "marco@gmail.com"},
		{"marco+a+b@gmail.com", "marco@gmail.com"},
		{"marco@googlemail.com", "marco@gmail.com"},
		// Plus addressing only on documented domains, dots preserved.
		{"mar.co+x@protonmail.com", "mar.co@protonmail.com"},
		{"mar.co+x@fastmail.com", "mar.co@fastmail.com"},
		{"marco+x@hotmail.com", "marco+x@hotmail.com"},
		{"marco+x@live.com", "marco+x@live.com"},
		{"mar.co+x@yahoo.com", "mar.co+x@yahoo.com"},
		{"marco-shop@yahoo.com", "marco-shop@yahoo.com"},
		{"mar.co+x@icloud.com", "mar.co+x@icloud.com"},
		{"mar.co@company.com", "mar.co@company.com"},
		// Existing lowercase and whitespace normalization.
		{"  Mar.Co+Shop@GMail.COM ", "marco@gmail.com"},
		// Nothing would be left: the local part is kept.
		{"+shop@gmail.com", "+shop@gmail.com"},
		{"...@gmail.com", "...@gmail.com"},
		// Trailing dot of the domain.
		{"marco+x@outlook.com.", "marco@outlook.com"},
	}
	for _, tc := range cases {
		got, err := CanonicalEmail(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("CanonicalEmail(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestCanonicalEmailInvalid(t *testing.T) {
	for _, in := range []string{"", "   ", "marco", "@gmail.com", "marco@", "marco@."} {
		if got, err := CanonicalEmail(in); !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("CanonicalEmail(%q) = %q, %v; want ErrInvalidEmail", in, got, err)
		}
	}
}

func TestNormalizeUnicode(t *testing.T) {
	// "é" composed (U+00E9) and decomposed (e + U+0301) are the same address.
	composed, decomposed := "andré@example.com", "andré@example.com"
	if Normalize(composed) != Normalize(decomposed) {
		t.Fatalf("NFC: %q != %q", Normalize(composed), Normalize(decomposed))
	}
	if got := Normalize(" ANDRÉ@Example.com "); got != composed {
		t.Fatalf("got %q", got)
	}
}

func TestSplitUsesLastAt(t *testing.T) {
	local, domain, err := Split(`"a@b"@example.com`)
	if err != nil || local != `"a@b"` || domain != "example.com" {
		t.Fatalf("got %q %q %v", local, domain, err)
	}
}
