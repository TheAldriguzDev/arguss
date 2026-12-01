// Package email analyzes email addresses for account correlation: provider
// normalization, disposable domains, feature extraction and pairwise
// similarity. It is pure: no Fiber, GORM or database access.
package email

import (
	"errors"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// ErrInvalidEmail rejects addresses without a local part and a domain.
var ErrInvalidEmail = errors.New("invalid email address")

// providerRule is the aliasing documented by one email provider.
type providerRule struct {
	// Dots in the local part are ignored by the provider.
	removeDots bool
	// Everything from the first '+' of the local part is ignored.
	removePlus bool
	// Domain of the canonical address (googlemail.com -> gmail.com).
	domain string
}

// providerRules lists, by exact domain, the aliasing each provider documents:
//   - gmail.com: dots ignored (support.google.com/mail/answer/7436150), plus
//     addressing (support.google.com/mail/answer/12096).
//   - googlemail.com: same mailbox as gmail.com (support.google.com/accounts/answer/16521710).
//   - outlook.com: plus addressing (support.microsoft.com/office/ccba89cb-141c-4a36-8c56-6d16a8556d2e).
//   - proton.me, protonmail.com: plus addressing (proton.me/support/addresses-and-aliases).
//   - fastmail.com: plus addressing (fastmail.help/hc/en-us/articles/360060591053).
//
// Any other domain, including other domains of the same providers (hotmail.com,
// live.com, Google Workspace domains), keeps its local part unchanged.
var providerRules = map[string]providerRule{
	"gmail.com":      {removeDots: true, removePlus: true, domain: "gmail.com"},
	"googlemail.com": {removeDots: true, removePlus: true, domain: "gmail.com"},
	"outlook.com":    {removePlus: true, domain: "outlook.com"},
	"proton.me":      {removePlus: true, domain: "proton.me"},
	"protonmail.com": {removePlus: true, domain: "protonmail.com"},
	"fastmail.com":   {removePlus: true, domain: "fastmail.com"},
}

// Normalize applies Argus's existing email normalization (trim and
// lowercase), plus Unicode NFC so equivalent characters compare equal.
func Normalize(address string) string {
	return norm.NFC.String(strings.ToLower(strings.TrimSpace(address)))
}

// Split returns the local part and domain of a normalized address, split at
// the last '@'. A trailing dot of the domain is dropped.
func Split(address string) (local, domain string, err error) {
	at := strings.LastIndex(address, "@")
	if at <= 0 {
		return "", "", ErrInvalidEmail
	}
	local, domain = address[:at], strings.TrimSuffix(address[at+1:], ".")
	if domain == "" {
		return "", "", ErrInvalidEmail
	}
	return local, domain, nil
}

// CanonicalEmail returns the address with the aliases supported by its
// provider removed (e.g. mar.co+shop@gmail.com -> marco@gmail.com). It is a
// matching key only: authentication always uses the original address.
func CanonicalEmail(address string) (string, error) {
	local, domain, err := Split(Normalize(address))
	if err != nil {
		return "", err
	}
	handle, domain := aliasHandle(local, domain)
	return canonicalLocal(handle, domain) + "@" + domain, nil
}

// aliasHandle removes the provider's plus-addressing suffix from the local
// part, keeping separators, and returns it with the canonical domain.
func aliasHandle(local, domain string) (string, string) {
	rule, ok := providerRules[domain]
	if !ok {
		return local, domain
	}
	// A leading '+' would leave nothing: keep the local part as is.
	if plus := strings.Index(local, "+"); rule.removePlus && plus > 0 {
		local = local[:plus]
	}
	return local, rule.domain
}

// canonicalLocal removes the dots of the handle when the provider ignores
// them. A handle made only of dots is kept, so the result is never empty.
func canonicalLocal(handle, domain string) string {
	rule := providerRules[domain]
	if !rule.removeDots {
		return handle
	}
	if undotted := strings.ReplaceAll(handle, ".", ""); undotted != "" {
		return undotted
	}
	return handle
}
