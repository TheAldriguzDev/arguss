package email

import "testing"

func TestIsDisposableEmail(t *testing.T) {
	cases := []struct {
		address string
		want    bool
	}{
		// Listed disposable providers.
		{"someone@mailinator.com", true},
		{"someone@yopmail.com", true},
		{"someone@guerrillamail.com", true},
		{"someone@10minutemail.com", true},
		// Normalization before the lookup.
		{"  Someone@MAILINATOR.com ", true},
		{"someone@mailinator.com.", true},
		// Subdomains match their listed parent domain.
		{"someone@inbox.mailinator.com", true},
		// Third-level entries under a public suffix (dynv6.net is one).
		{"someone@0-mailer.dynv6.net", true},
		{"someone@dynv6.net", false},
		// Legitimate providers.
		{"someone@gmail.com", false},
		{"someone@googlemail.com", false},
		{"someone@outlook.com", false},
		{"someone@hotmail.com", false},
		{"someone@yahoo.com", false},
		{"someone@proton.me", false},
		{"someone@icloud.com", false},
		{"someone@fastmail.com", false},
		{"someone@uic.edu", false},
		// A listed name as a label of another domain does not match.
		{"someone@mailinator.com.example.org", false},
		{"someone@argus-synthetic-provider.com", false},
		// Malformed addresses.
		{"", false},
		{"mailinator.com", false},
		{"someone@", false},
	}
	for _, tc := range cases {
		if got := IsDisposableEmail(tc.address); got != tc.want {
			t.Errorf("IsDisposableEmail(%q) = %v, want %v", tc.address, got, tc.want)
		}
	}
}

func TestDisposableListLoaded(t *testing.T) {
	// The snapshot has 10,487 domains, one per line.
	if n := len(disposableDomains); n != 10487 {
		t.Fatalf("loaded %d domains", n)
	}
	got := loadDomains("# comment\n\n A.example \nb.example.\n")
	if len(got) != 2 || !got["a.example"] || !got["b.example"] {
		t.Fatalf("got %v", got)
	}
}

func TestTopLevelDomainsNeverMatch(t *testing.T) {
	for _, domain := range []string{"com", "net", ""} {
		if IsDisposableDomain(domain) {
			t.Errorf("%q matched", domain)
		}
	}
}
