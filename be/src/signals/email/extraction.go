package email

import (
	"sort"
	"strings"
	"unicode"
)

// TokenSeparator joins the sorted alphabetic tokens of the token key.
const TokenSeparator = "|"

// Features is the structured description of an email address used for
// correlation. Empty strings and slices mean the feature is missing: they
// are never matching evidence.
type Features struct {
	IsDisposable bool `json:"isDisposable"`
	// Matching key with the provider's aliases removed. Not for authentication.
	CanonicalEmail string `json:"canonicalEmail"`
	// Domain of the canonical email (googlemail.com becomes gmail.com).
	Domain string `json:"domain"`
	// Local part without the provider's plus suffix, separators preserved.
	Handle string `json:"handle"`
	// Handle with only its letters and digits (separators removed).
	NormalizedHandle string `json:"normalizedHandle"`
	// Letters of the handle, in order, without digits or separators.
	AlphabeticStem string `json:"alphabeticStem"`
	// Runs of letters, in order.
	AlphabeticTokens []string `json:"alphabeticTokens"`
	// Runs of digits, in order, leading zeros preserved.
	NumericTokens []string `json:"numericTokens"`
	// Sorted alphabetic tokens joined by TokenSeparator: order-independent.
	TokenKey string `json:"tokenKey"`
}

// Extract computes the features of an address. It fails only when the
// address has no local part or domain.
// Example: marco.rossi1969+shop@gmail.com -> handle marco.rossi1969,
// normalized handle marcorossi1969, stem marcorossi, tokens [marco rossi],
// numbers [1969], token key marco|rossi.
func Extract(address string) (Features, error) {
	local, domain, err := Split(Normalize(address))
	if err != nil {
		return Features{}, err
	}

	handle, canonicalDomain := aliasHandle(local, domain)
	alphabetic, numeric := tokenize(handle)

	return Features{
		IsDisposable:     IsDisposableDomain(domain),
		CanonicalEmail:   canonicalLocal(handle, canonicalDomain) + "@" + canonicalDomain,
		Domain:           canonicalDomain,
		Handle:           handle,
		NormalizedHandle: strings.Join(alphanumericRuns(handle), ""),
		AlphabeticStem:   strings.Join(alphabetic, ""),
		AlphabeticTokens: alphabetic,
		NumericTokens:    numeric,
		TokenKey:         tokenKey(alphabetic),
	}, nil
}

// tokenize splits the handle into runs of letters and runs of digits, in
// order. Any other character (dot, underscore, hyphen, ...) is a separator.
// Both slices are never nil.
func tokenize(handle string) (alphabetic, numeric []string) {
	alphabetic, numeric = []string{}, []string{}
	for _, run := range alphanumericRuns(handle) {
		if runeKind([]rune(run)[0]) == 2 {
			numeric = append(numeric, run)
		} else {
			alphabetic = append(alphabetic, run)
		}
	}
	return alphabetic, numeric
}

// alphanumericRuns splits a string into maximal runs of letters or of
// digits (Unicode-aware), dropping every other character.
func alphanumericRuns(s string) []string {
	runs := []string{}
	var current []rune
	kind := 0 // 0 none, 1 letters, 2 digits
	for _, r := range s {
		next := runeKind(r)
		if next != kind && len(current) > 0 {
			runs = append(runs, string(current))
			current = nil
		}
		if next != 0 {
			current = append(current, r)
		}
		kind = next
	}
	if len(current) > 0 {
		runs = append(runs, string(current))
	}
	return runs
}

// runeKind classifies a rune: 1 letter (combining marks included, so
// scripts using them are not split), 2 decimal digit, 0 separator.
func runeKind(r rune) int {
	switch {
	case unicode.IsLetter(r) || unicode.IsMark(r):
		return 1
	case unicode.IsDigit(r):
		return 2
	default:
		return 0
	}
}

// tokenKey sorts a copy of the tokens and joins them; empty without tokens.
func tokenKey(tokens []string) string {
	sorted := append([]string{}, tokens...)
	sort.Strings(sorted)
	return strings.Join(sorted, TokenSeparator)
}
