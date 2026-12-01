package email

import (
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// Signals produced by comparing two addresses, always reported in this order.
const (
	SignalCanonicalEmail   = "canonical_email_match"
	SignalHandle           = "email_handle_match"
	SignalStem             = "email_stem_match"
	SignalToken            = "email_token_match"
	SignalNumeric          = "email_numeric_match"
	SignalHandleSimilarity = "email_handle_similarity"
	SignalStemSimilarity   = "email_stem_similarity"
)

// Thresholds of the weak email evidence. Canonical email matches never
// depend on them.
const (
	// Minimum number of letters in the alphabetic stem of both addresses for
	// any handle, stem, token or fuzzy evidence. Shorter stems (marco, anna,
	// jd in jd1985) are too common to tell people apart.
	MinDistinctiveLength = 6
	// Minimum length of a numeric token used as evidence: single digits are
	// too common.
	MinNumericTokenLength = 2
	// Minimum normalized Levenshtein similarity of two different handles or
	// stems to produce a fuzzy signal.
	FuzzySimilarityThreshold = 0.8
)

// genericHandles are role or placeholder names shared by unrelated people.
// They never produce handle, stem, token or fuzzy evidence.
var genericHandles = map[string]bool{
	"admin": true, "administrator": true, "info": true, "contact": true, "support": true,
	"help": true, "hello": true, "sales": true, "office": true, "mail": true, "email": true,
	"team": true, "test": true, "user": true, "noreply": true, "webmaster": true,
	"postmaster": true, "billing": true, "account": true, "accounts": true, "service": true,
	"newsletter": true, "marketing": true, "contactus": true,
}

// Comparison is the email evidence between two addresses. Similarities are
// nil when a feature is missing on either side (no evidence), rounded to
// three decimals otherwise.
type Comparison struct {
	Signals          []string `json:"signals"`
	HandleSimilarity *float64 `json:"handleSimilarity,omitempty"`
	StemSimilarity   *float64 `json:"stemSimilarity,omitempty"`
}

// Has reports whether the comparison produced the signal.
func (c Comparison) Has(signal string) bool {
	return slices.Contains(c.Signals, signal)
}

// Compare evaluates every email signal between two addresses. Numeric
// compatibility is reported only alongside alphabetic or handle evidence,
// never on its own. Same domain and disposable providers are not signals.
func Compare(a, b Features) Comparison {
	c := Comparison{Signals: []string{}}
	c.HandleSimilarity = Similarity(a.NormalizedHandle, b.NormalizedHandle)
	c.StemSimilarity = Similarity(a.AlphabeticStem, b.AlphabeticStem)

	add := func(signal string, ok bool) {
		if ok {
			c.Signals = append(c.Signals, signal)
		}
	}
	evidence := distinctive(a) && distinctive(b)
	handleMatch := evidence && a.NormalizedHandle == b.NormalizedHandle
	stemMatch := evidence && a.AlphabeticStem == b.AlphabeticStem
	tokenMatch := evidence && len(a.AlphabeticTokens) > 1 && a.TokenKey == b.TokenKey
	handleFuzzy := evidence && fuzzy(c.HandleSimilarity)
	stemFuzzy := evidence && fuzzy(c.StemSimilarity)
	alphabetic := handleMatch || stemMatch || tokenMatch || handleFuzzy || stemFuzzy

	add(SignalCanonicalEmail, a.CanonicalEmail != "" && a.CanonicalEmail == b.CanonicalEmail)
	add(SignalHandle, handleMatch)
	add(SignalStem, stemMatch)
	add(SignalToken, tokenMatch)
	add(SignalNumeric, alphabetic && NumericCompatible(a.NumericTokens, b.NumericTokens))
	add(SignalHandleSimilarity, handleFuzzy)
	add(SignalStemSimilarity, stemFuzzy)
	return c
}

// distinctive reports whether an address can support handle, stem, token
// or fuzzy evidence: its alphabetic stem has at least MinDistinctiveLength
// letters, and neither the stem nor the normalized handle is generic. Letters
// are required because handles that are mostly digits (jd1985, e2eab2026)
// would otherwise match on numbers alone.
func distinctive(f Features) bool {
	return utf8.RuneCountInString(f.AlphabeticStem) >= MinDistinctiveLength &&
		!genericHandles[f.AlphabeticStem] && !genericHandles[f.NormalizedHandle]
}

// fuzzy reports whether a similarity is high but not an exact match, which
// the exact signals already cover.
func fuzzy(similarity *float64) bool {
	return similarity != nil && *similarity >= FuzzySimilarityThreshold && *similarity < 1
}

// NumericCompatible reports whether any numeric token of a is compatible
// with one of b: identical, or a four-digit token and its two-digit suffix
// (1969 and 69). Tokens shorter than MinNumericTokenLength are ignored.
func NumericCompatible(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if numbersCompatible(x, y) {
				return true
			}
		}
	}
	return false
}

// numbersCompatible compares two numeric tokens, leading zeros included.
func numbersCompatible(x, y string) bool {
	if len(x) < MinNumericTokenLength || len(y) < MinNumericTokenLength {
		return false
	}
	if x == y {
		return true
	}
	if len(x) == 2 && len(y) == 4 {
		x, y = y, x
	}
	return len(x) == 4 && len(y) == 2 && strings.HasSuffix(x, y)
}

// Similarity returns the normalized Levenshtein similarity of two strings,
// 1 - distance / max(length), comparing Unicode characters, rounded to
// three decimals. It returns nil (no evidence) when either string is empty.
func Similarity(a, b string) *float64 {
	ra, rb := []rune(a), []rune(b)
	if len(ra) == 0 || len(rb) == 0 {
		return nil
	}
	s := 1 - float64(Levenshtein(a, b))/float64(max(len(ra), len(rb)))
	s = math.Round(s*1000) / 1000
	return &s
}

// Levenshtein returns the edit distance between two strings, counting
// insertions, deletions and substitutions of Unicode characters.
func Levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	previous := make([]int, len(rb)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		current := make([]int, len(rb)+1)
		current[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
		}
		previous = current
	}
	return previous[len(rb)]
}
