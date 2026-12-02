package detection

import (
	"strings"
	"unicode"

	"argus_be/src/database/models"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// streetSimilarity is the minimum similarity of two street names, in [0, 1],
// for two addresses to match. It tolerates small typos ("via rome").
const streetSimilarity = 0.85

// abbreviations expands common street abbreviations (dots already removed).
var abbreviations = map[string]string{
	"v": "via", "vle": "viale", "p": "piazza", "pza": "piazza", "pzza": "piazza",
	"cso": "corso", "lgo": "largo", "vic": "vicolo",
	"st": "street", "rd": "road", "ave": "avenue", "av": "avenue", "blvd": "boulevard", "sq": "square",
}

// NormalizeAddress returns the canonical form of an address: lowercase, no
// accents or punctuation, abbreviations expanded, and postal code, house
// number and country without separators ("P.zza Leonardo da Vinci" →
// "piazza leonardo da vinci", "20 133" → "20133", "12/A" → "12a").
func NormalizeAddress(a models.Address) models.Address {
	return models.Address{
		Street:     words(a.Street, true),
		Number:     compact(a.Number),
		PostalCode: compact(a.PostalCode),
		City:       words(a.City, false),
		Country:    compact(a.Country),
	}
}

// CompleteAddress reports whether every field of a normalized address is
// non-empty. Values made only of spaces or punctuation pass the request
// validation but are empty once normalized: such addresses are rejected and
// never compared.
func CompleteAddress(a *models.Address) bool {
	return a != nil && a.Street != "" && a.Number != "" && a.PostalCode != "" && a.City != "" && a.Country != ""
}

// sameAddress reports whether two complete normalized addresses share
// country, postal code and house number, and have similar streets. The city
// is ignored: the postal code determines it, and its name has several
// spellings. Incomplete addresses (e.g. stored before validation after
// normalization existed) never match.
func sameAddress(a, b *models.Address) bool {
	if !CompleteAddress(a) || !CompleteAddress(b) {
		return false
	}
	if a.Country != b.Country || a.PostalCode != b.PostalCode || a.Number != b.Number {
		return false
	}
	return similarity(a.Street, b.Street) >= streetSimilarity
}

// words splits s into folded words and, if expand is set, expands abbreviations.
func words(s string, expand bool) string {
	fields := strings.FieldsFunc(fold(s), notAlphanumeric)
	for i, field := range fields {
		if full, ok := abbreviations[field]; ok && expand {
			fields[i] = full
		}
	}
	return strings.Join(fields, " ")
}

// compact keeps only the folded letters and digits of s.
func compact(s string) string {
	return strings.Join(strings.FieldsFunc(fold(s), notAlphanumeric), "")
}

// fold lowercases s, strips accents and removes dots ("P.zza" → "pzza").
func fold(s string) string {
	s, _, _ = transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s)
	return strings.ReplaceAll(strings.ToLower(s), ".", "")
}

func notAlphanumeric(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// similarity is 1 minus the edit distance of a and b divided by the longer length.
func similarity(a, b string) float64 {
	x, y := []rune(a), []rune(b)
	longest := max(len(x), len(y))
	if longest == 0 {
		return 1
	}
	return 1 - float64(levenshtein(x, y))/float64(longest)
}

// levenshtein returns the minimum number of single-character insertions,
// deletions and substitutions turning a into b.
func levenshtein(a, b []rune) int {
	previous := make([]int, len(b)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := range a {
		current := make([]int, len(b)+1)
		current[0] = i + 1
		for j := range b {
			cost := 1
			if a[i] == b[j] {
				cost = 0
			}
			current[j+1] = min(previous[j+1]+1, current[j]+1, previous[j]+cost)
		}
		previous = current
	}
	return previous[len(b)]
}
