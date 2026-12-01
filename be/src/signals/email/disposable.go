package email

import (
	_ "embed"
	"strings"
)

// disposableList is a local snapshot of disposable_email_blocklist.conf from
// https://github.com/disposable-email-domains/disposable-email-domains
// (license CC0 1.0), commit 41ba78282d3e9a0b4f27d5d5f2c1d1d59ea82518
// (2026-11-30), retrieved on 2026-11-30: 10,487 domains, SHA-256
// 50f6ae4e6e6d81825ac78f79651c99631027faf146989186332a93382271418d.
// To update it, replace the file with a newer version and update this comment.
//
//go:embed disposable_domains.txt
var disposableList string

// disposableDomains is the set of listed domains, loaded once at startup.
var disposableDomains = loadDomains(disposableList)

// loadDomains parses one domain per line, skipping blank lines and comments.
func loadDomains(list string) map[string]bool {
	domains := map[string]bool{}
	for line := range strings.SplitSeq(list, "\n") {
		domain := normalizeDomain(line)
		if domain != "" && !strings.HasPrefix(domain, "#") {
			domains[domain] = true
		}
	}
	return domains
}

// normalizeDomain lowercases a domain and drops spaces and a trailing dot.
func normalizeDomain(domain string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(domain)), ".")
}

// IsDisposableDomain reports whether the domain, or one of its parent
// domains, is listed. The dataset lists registrable domains only (second
// level, or third level under a public suffix) and expects subdomains to
// match them, so mail.mailinator.com matches mailinator.com. Single labels
// (top-level domains) are never looked up.
func IsDisposableDomain(domain string) bool {
	domain = normalizeDomain(domain)
	for strings.Contains(domain, ".") {
		if disposableDomains[domain] {
			return true
		}
		_, domain, _ = strings.Cut(domain, ".")
	}
	return false
}

// IsDisposableEmail reports whether the address uses a disposable email
// provider. Malformed addresses are not disposable. It is an account-level
// indicator only: two accounts using disposable providers are not linked.
func IsDisposableEmail(address string) bool {
	_, domain, err := Split(Normalize(address))
	return err == nil && IsDisposableDomain(domain)
}
