package route

import (
	"encoding/json"
	"strings"
	"testing"

	"argus_be/src/database"
	emailDAO "argus_be/src/database/DAO/email"
	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/detection"
	"argus_be/src/server/handler/service"
	"argus_be/src/signals/email"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// letters returns n random lowercase letters, so synthetic handles never
// match existing records.
func letters(n int) string {
	s := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r + 'g' - '0'
		}
		return r
	}, strings.ReplaceAll(uuid.NewString()+uuid.NewString(), "-", ""))
	return s[:n]
}

// emailAccount creates an account with the email features of address.
func emailAccount(t *testing.T, db *gorm.DB, address string) models.Account {
	t.Helper()
	account := testdb.Account(t, db)
	f, err := email.Extract(address)
	if err != nil {
		t.Fatal(err)
	}
	if err := emailDAO.CreateEmailFeatures(db, emailDAO.FromFeatures(account.ID, f)); err != nil {
		t.Fatal(err)
	}
	return account
}

// redeemDetails redeems the code and returns the detection details.
func redeemDetails(t *testing.T, c client, code string) (string, service.DetectionDetails) {
	t.Helper()
	status, body, err := c.send(newApp(t), "application/json", `{"code":"`+code+`"}`)
	if err != nil || status != 201 {
		t.Fatalf("status=%d err=%v body=%s", status, err, body)
	}
	var res service.RedeemResponse
	if err := json.Unmarshal(body, &res); err != nil || res.Detection == nil {
		t.Fatalf("body %s: %v", body, err)
	}
	return res.Status, *res.Detection
}

// A and B use different browsers; only their emails can link them.
func TestRedeemEmailCorrelation(t *testing.T) {
	cases := []struct {
		name         string
		emailA       func(stem string) string
		emailB       func(stem string) string
		aRedeems     bool
		wantScore    int
		wantStatus   string
		wantSignal   detection.Signal
		wantEvidence int
		// Correlation of the weighted model for that email evidence.
		wantCorrelation int
	}{
		{"canonical match, prior redemption",
			func(s string) string { return s[:4] + "." + s[4:] + "@gmail.com" }, func(s string) string { return s + "+b@googlemail.com" },
			true, detection.CanonicalEmailScore, "pending_review", detection.SignalCanonicalEmail, detection.CanonicalEmailScore, 95},
		{"canonical match, no prior redemption",
			func(s string) string { return s + "+a@gmail.com" }, func(s string) string { return s + "+b@gmail.com" },
			false, 0, "approved", detection.SignalCanonicalEmail, detection.CanonicalEmailScore, 95},
		{"cross-provider handle, prior redemption",
			func(s string) string { return s + "69@gmail.com" }, func(s string) string { return s + "69@outlook.com" },
			// Email score 65 (hierarchy unchanged) -> correlation 75.1.
			true, 75, "approved", detection.SignalEmailHandle, detection.EmailHandleScore, 75},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTransaction(t)
			db := database.DB
			promotion := testdb.Promotion(t, db, true)
			stem := letters(10)
			a, b := emailAccount(t, db, tc.emailA(stem)), emailAccount(t, db, tc.emailB(stem))

			if tc.aRedeems {
				if res := redeemCode(t, newApp(t), newClient(t, a.ID, uuid.New(), uuid.New()), promotion.Code); res.Status != "approved" {
					t.Fatalf("A: %+v", res)
				}
			}
			status, details := redeemDetails(t, newClient(t, b.ID, uuid.New(), uuid.New()), promotion.Code)

			r := storedRedemptions(t, db, b.ID)[0]
			if status != tc.wantStatus || r.Status != tc.wantStatus || r.RiskScore != tc.wantScore || details.RiskScore != tc.wantScore {
				t.Fatalf("status=%s stored=%s score=%d", status, r.Status, r.RiskScore)
			}

			// The linked account is recorded, with its email evidence, even
			// without a prior redemption. Intentional change: an exact
			// canonical match is now a graph edge (depth 1, path B -> A);
			// weaker email evidence stays pairwise (depth 0, empty path).
			reasons, linked := decodeAssessment(t, r)
			wantPath, wantDepth := []uuid.UUID{}, 0
			if tc.wantSignal == detection.SignalCanonicalEmail {
				wantPath, wantDepth = []uuid.UUID{b.ID, a.ID}, 1
			}
			if len(linked) != 1 || linked[0].AccountID != a.ID || linked[0].CorrelationType != detection.CorrelationEmail ||
				!equalJSON(t, linked[0].Path, wantPath) || linked[0].Depth != wantDepth ||
				linked[0].EmailEvidence == nil || linked[0].EmailEvidence.Score != tc.wantEvidence ||
				linked[0].CorrelationScore != tc.wantCorrelation || linked[0].MatchingSignals[0] != tc.wantSignal {
				t.Fatalf("linked %s", r.PotentialLinkedAccounts)
			}
			if !tc.aRedeems {
				if len(reasons) != 0 {
					t.Fatalf("reasons %s", r.Reasons)
				}
				return
			}
			if len(reasons) != 1 || reasons[0].Code != detection.ReasonEmailLinkedAccountRedemption || *reasons[0].MatchedAccountID != a.ID ||
				reasons[0].Score != tc.wantScore || reasons[0].EmailEvidence == nil || reasons[0].EmailEvidence.Explanation == "" {
				t.Fatalf("reasons %s", r.Reasons)
			}
			if details.Email.Features == nil || details.Email.Retrieval.Candidates < 1 || details.Email.Retrieval.Linked != 1 {
				t.Fatalf("email details %+v", details.Email)
			}
		})
	}
}

// Browser and email evidence matching the same account give one linked
// account with both, combined by the weighted model: cookie (86.7) and
// canonical email (95.3) are complementary, 99.96 together (intentional
// change: it was their maximum, 95).
func TestRedeemBrowserAndEmailSameAccount(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	stem := letters(10)
	device, local := uuid.New(), uuid.New()
	a, b := emailAccount(t, db, stem+"+a@gmail.com"), emailAccount(t, db, stem+"+b@gmail.com")
	testdb.Observation(t, db, a.ID, "signup", &device, &local)
	redeemCode(t, newApp(t), newClient(t, a.ID, device, local), promotion.Code)

	status, _ := redeemDetails(t, newClient(t, b.ID, device, uuid.New()), promotion.Code)
	r := storedRedemptions(t, db, b.ID)[0]
	reasons, linked := decodeAssessment(t, r)
	// In-memory test requests come from 0.0.0.0, which is not a reliable
	// client address: no IP evidence (it was ip_address before the network
	// metadata fix).
	want := []detection.Signal{detection.SignalDeviceCookieID, detection.SignalCanonicalEmail,
		detection.SignalEmailHandle, detection.SignalEmailStem}
	if status != "pending_review" || r.RiskScore != 100 || len(linked) != 1 ||
		linked[0].CorrelationType != detection.CorrelationDirect || !equalJSON(t, linked[0].MatchingSignals, want) || len(reasons) != 1 {
		t.Fatalf("score=%d linked=%s reasons=%s", r.RiskScore, r.PotentialLinkedAccounts, r.Reasons)
	}
}

// A disposable email alone is an account-level flag: no link, no risk.
func TestRedeemDisposableEmail(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	account := emailAccount(t, db, letters(10)+"@mailinator.com")
	emailAccount(t, db, letters(10)+"@mailinator.com") // same provider, unrelated

	status, details := redeemDetails(t, newClient(t, account.ID, uuid.New(), uuid.New()), promotion.Code)
	if status != "approved" || details.RiskScore != 0 || len(details.PotentialLinkedAccounts) != 0 ||
		details.Email.Features == nil || !details.Email.Features.IsDisposable {
		t.Fatalf("status=%s details=%+v", status, details)
	}
}

// Accounts without stored features (created before the backfill) are
// assessed with browser evidence only.
func TestRedeemWithoutEmailFeatures(t *testing.T) {
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	account := testdb.Account(t, db)

	status, details := redeemDetails(t, newClient(t, account.ID, uuid.New(), uuid.New()), promotion.Code)
	if status != "approved" || !details.Email.Retrieval.FeaturesMissing || details.Email.Features != nil {
		t.Fatalf("status=%s email=%+v", status, details.Email)
	}
}
