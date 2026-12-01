package email

import (
	"errors"
	"reflect"
	"testing"
)

func TestExtractExample(t *testing.T) {
	got, err := Extract("marco.rossi1969+shopping@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	want := Features{
		IsDisposable:     false,
		CanonicalEmail:   "marcorossi1969@gmail.com",
		Domain:           "gmail.com",
		Handle:           "marco.rossi1969",
		NormalizedHandle: "marcorossi1969",
		AlphabeticStem:   "marcorossi",
		AlphabeticTokens: []string{"marco", "rossi"},
		NumericTokens:    []string{"1969"},
		TokenKey:         "marco|rossi",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestExtract(t *testing.T) {
	cases := []struct {
		address                               string
		handle, normalized, stem, key, domain string
		alphabetic, numeric                   []string
	}{
		// Order of tokens is preserved; the key is order-independent.
		{"rossi.marco69@outlook.com", "rossi.marco69", "rossimarco69", "rossimarco", "marco|rossi", "outlook.com",
			[]string{"rossi", "marco"}, []string{"69"}},
		// Separators: dot, underscore, hyphen; repeated tokens kept.
		{"anna_maria-anna@example.com", "anna_maria-anna", "annamariaanna", "annamariaanna", "anna|anna|maria", "example.com",
			[]string{"anna", "maria", "anna"}, []string{}},
		// Leading zeros and several numeric tokens.
		{"j007.bond0042@example.com", "j007.bond0042", "j007bond0042", "jbond", "bond|j", "example.com",
			[]string{"j", "bond"}, []string{"007", "0042"}},
		// Numeric-only handle: no alphabetic features.
		{"123456@example.com", "123456", "123456", "", "", "example.com", []string{}, []string{"123456"}},
		// Plus suffix kept where the provider does not document it.
		{"marco+shop@company.com", "marco+shop", "marcoshop", "marcoshop", "marco|shop", "company.com",
			[]string{"marco", "shop"}, []string{}},
		// Plus suffix removed for Gmail, googlemail becomes gmail; dots stay in the handle.
		{"mar.co+x@googlemail.com", "mar.co", "marco", "marco", "co|mar", "gmail.com",
			[]string{"mar", "co"}, []string{}},
		// Short handle.
		{"a@example.com", "a", "a", "a", "a", "example.com", []string{"a"}, []string{}},
		// Separators only: every similarity feature is empty.
		{"._-@example.com", "._-", "", "", "", "example.com", []string{}, []string{}},
		// Unicode letters and digits, decomposed input normalized to NFC.
		{"josé.müller٣@example.com", "josé.müller٣", "josémüller٣", "josémüller", "josé|müller", "example.com",
			[]string{"josé", "müller"}, []string{"٣"}},
		// Combining marks stay inside their token (Devanagari).
		{"नमस्ते.raj@example.com", "नमस्ते.raj", "नमस्तेraj", "नमस्तेraj", "raj|नमस्ते", "example.com",
			[]string{"नमस्ते", "raj"}, []string{}},
	}
	for _, tc := range cases {
		f, err := Extract(tc.address)
		if err != nil {
			t.Fatalf("%s: %v", tc.address, err)
		}
		if f.Handle != tc.handle || f.NormalizedHandle != tc.normalized || f.AlphabeticStem != tc.stem ||
			f.TokenKey != tc.key || f.Domain != tc.domain ||
			!reflect.DeepEqual(f.AlphabeticTokens, tc.alphabetic) || !reflect.DeepEqual(f.NumericTokens, tc.numeric) {
			t.Errorf("%s: got %+v", tc.address, f)
		}
	}
}

func TestExtractDisposable(t *testing.T) {
	f, err := Extract("synthetic+x@mailinator.com")
	if err != nil || !f.IsDisposable || f.CanonicalEmail != "synthetic+x@mailinator.com" {
		t.Fatalf("got %+v %v", f, err)
	}
}

func TestExtractInvalid(t *testing.T) {
	for _, in := range []string{"", "no-at-sign", "@example.com", "user@"} {
		if _, err := Extract(in); !errors.Is(err, ErrInvalidEmail) {
			t.Errorf("Extract(%q): %v", in, err)
		}
	}
}

// Slices are never nil, so they are stored as '{}' and serialize as [].
func TestExtractNeverNil(t *testing.T) {
	f, err := Extract("._-@example.com")
	if err != nil || f.AlphabeticTokens == nil || f.NumericTokens == nil {
		t.Fatalf("got %#v %v", f, err)
	}
}
