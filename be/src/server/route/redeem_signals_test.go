package route

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"argus_be/src/database"
	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/detection"
	"argus_be/src/server/handler/browser"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// Synthetic FingerprintJS payloads: a laptop profile and a different device.
// The screen widths are random per test binary, so the device hashes never
// match observations committed by other runs (e.g. E2E experiments).
var (
	laptopComponents = fmt.Sprintf(`{"screenResolution":[%d,982],"colorDepth":30,"colorGamut":"p3","hardwareConcurrency":8,`+
		`"timezone":"Europe/Rome","platform":"MacIntel","touchSupport":{"maxTouchPoints":0,"touchEvent":false,"touchStart":false}}`, 1000+rand.IntN(9000))
	phoneComponents = fmt.Sprintf(`{"screenResolution":[%d,430],"colorDepth":24,"colorGamut":"p3","hardwareConcurrency":6,`+
		`"timezone":"Europe/Rome","platform":"iPhone","touchSupport":{"maxTouchPoints":5,"touchEvent":true,"touchStart":true}}`, 10000+rand.IntN(9000))
)

// fingerprintHeaders returns the request headers of a browser reporting the
// visitor ID, version and components.
func fingerprintHeaders(visitor, version, components string) map[string]string {
	return map[string]string{
		browser.FingerprintHeader: `{"visitorId":"` + visitor + `","version":"` + version + `","components":` + components + `}`,
		"User-Agent":              "Mozilla/5.0 (synthetic)",
		"Accept-Language":         "it-IT,it;q=0.9",
	}
}

// newVisitor returns a fresh 32-character hexadecimal visitor ID.
func newVisitor() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "")
}

// withHeaders returns a client of the account with fresh identifiers and the
// given extra headers.
func withHeaders(t *testing.T, accountID uuid.UUID, headers map[string]string) client {
	c := newClient(t, accountID, uuid.New(), uuid.New())
	c.headers = headers
	return c
}

// redeemWith sends a redemption with the body and returns the stored one.
func redeemWith(t *testing.T, c client, accountID uuid.UUID, body string) models.Redemption {
	t.Helper()
	status, resp, err := c.send(newApp(t), "application/json", body)
	if err != nil || status != 201 {
		t.Fatalf("status=%d err=%v body=%s", status, err, resp)
	}
	stored := storedRedemptions(t, database.DB, accountID)
	return stored[len(stored)-1]
}

// linkedSignals returns the signals of the only linked account (nil if none).
func linkedSignals(t *testing.T, r models.Redemption) []detection.Signal {
	t.Helper()
	_, linked := decodeAssessment(t, r)
	if len(linked) == 0 {
		return nil
	}
	if len(linked) != 1 {
		t.Fatalf("linked %s", r.PotentialLinkedAccounts)
	}
	return linked[0].MatchingSignals
}

// The redeem observation stores the validated fingerprint, the device hash,
// the bounded headers and the address as submitted and normalized.
func TestRedeemPersistsSignals(t *testing.T) {
	newApp(t) // loads the test configuration (JWT secret) before signing sessions
	useTransaction(t)
	promotion := testdb.Promotion(t, database.DB, true)
	account := testdb.Account(t, database.DB)
	visitor := newVisitor()
	components := strings.Replace(laptopComponents, `"colorDepth"`, `"canvas":"dropped","colorDepth"`, 1)
	c := withHeaders(t, account.ID, fingerprintHeaders(visitor, "5.3.0", components))

	address := `{"street":"  P.zza Leonardo da Vinci, ","number":"32/A","postalCode":"20 133","city":"Milàno","country":"IT"}`
	r := redeemWith(t, c, account.ID, `{"code":"`+promotion.Code+`","address":`+address+`}`)
	o := r.Observation
	if o == nil || o.FingerprintID == nil || *o.FingerprintID != visitor || o.FingerprintVersion == nil || *o.FingerprintVersion != "5.3.0" {
		t.Fatalf("fingerprint %+v", o)
	}
	if o.DeviceHash == nil || len(o.FingerprintComponents) != 7 || o.FingerprintComponents["canvas"] != nil {
		t.Fatalf("components %s hash %v", o.FingerprintComponents, o.DeviceHash)
	}
	if o.UserAgent == nil || *o.UserAgent != "Mozilla/5.0 (synthetic)" || o.AcceptLanguage == nil || o.IPAddress != nil {
		t.Fatalf("network %v %v %v", o.UserAgent, o.AcceptLanguage, o.IPAddress)
	}
	wantOriginal := models.Address{Street: "  P.zza Leonardo da Vinci, ", Number: "32/A", PostalCode: "20 133", City: "Milàno", Country: "IT"}
	wantNormalized := models.Address{Street: "piazza leonardo da vinci", Number: "32a", PostalCode: "20133", City: "milano", Country: "it"}
	if o.Address == nil || *o.Address != wantOriginal || o.NormalizedAddress == nil || *o.NormalizedAddress != wantNormalized {
		t.Fatalf("address %+v normalized %+v", o.Address, o.NormalizedAddress)
	}

	// A browser of another device stores a different hash.
	other := testdb.Account(t, database.DB)
	r = redeemWith(t, withHeaders(t, other.ID, fingerprintHeaders(newVisitor(), "5.3.0", phoneComponents)), other.ID, `{"code":"`+promotion.Code+`"}`)
	if r.Observation.DeviceHash == nil || *r.Observation.DeviceHash == *o.DeviceHash || r.Observation.Address != nil {
		t.Fatalf("other device %+v", r.Observation)
	}
}

// Signup and login observations store the same signals.
func TestSignupAndLoginPersistSignals(t *testing.T) {
	app := newApp(t)
	useTransaction(t)
	visitor := newVisitor()
	headers := fingerprintHeaders(visitor, "5.3.0", laptopComponents)
	email := "signals-" + uuid.NewString() + "@argus.test"

	post := func(path, body string) {
		t.Helper()
		req := httptest.NewRequest("POST", path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(browser.LocalIDHeader, uuid.NewString())
		req.AddCookie(&http.Cookie{Name: browser.DeviceCookieName, Value: uuid.NewString()})
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		resp, err := app.Test(req, -1)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode >= 300 {
			t.Fatalf("%s: status=%d", path, resp.StatusCode)
		}
	}
	post("/auth/signup", `{"firstName":"Signals","lastName":"Synthetic","email":"`+email+`","password":"synthetic-password"}`)
	post("/auth/login", `{"email":"`+email+`","password":"synthetic-password"}`)

	var observations []models.Observation
	err := database.DB.Joins("JOIN accounts ON accounts.id = observations.account_id").
		Where("accounts.email = ?", email).Order("event_type DESC").Find(&observations).Error
	if err != nil || len(observations) != 2 || observations[0].EventType != "signup" || observations[1].EventType != "login" {
		t.Fatalf("observations %+v err=%v", observations, err)
	}
	for _, o := range observations {
		if o.FingerprintID == nil || *o.FingerprintID != visitor || o.DeviceHash == nil || *o.DeviceHash != *observations[0].DeviceHash ||
			o.UserAgent == nil || o.AcceptLanguage == nil || len(o.FingerprintComponents) != 7 {
			t.Fatalf("%s observation %+v", o.EventType, o)
		}
	}
}

// Fingerprint evidence links accounts with fresh identifiers; visitor IDs of
// different versions and invalid fingerprints never do. Scores follow the
// weighted model (intentional change from the additive weights: fingerprint
// evidence alone stays below the review threshold).
func TestRedeemFingerprintCorrelation(t *testing.T) {
	newApp(t) // loads the test configuration (JWT secret) before signing sessions
	visitor := newVisitor()
	cases := []struct {
		name        string
		headers     map[string]string
		wantScore   int
		wantStatus  string
		wantSignals []detection.Signal
	}{
		// z = -3 + 3.5 (visitor ID + hash) + 0.2 (headers) = 0.7: 66.8.
		{"same visitor ID and device", fingerprintHeaders(visitor, "5.3.0", laptopComponents), 67, "approved",
			[]detection.Signal{detection.SignalFingerprintID, detection.SignalDeviceHash, detection.SignalHTTPHeaders}},
		// Hash + headers: z = -3 + 1.4 + 0.2: 19.8.
		{"same visitor ID, other library version", fingerprintHeaders(visitor, "5.4.0", laptopComponents), 20, "approved",
			[]detection.Signal{detection.SignalDeviceHash, detection.SignalHTTPHeaders}},
		{"same visitor ID, unknown version", map[string]string{browser.FingerprintHeader: `{"visitorId":"` + visitor + `","components":` + laptopComponents + `}`}, 17, "approved",
			[]detection.Signal{detection.SignalDeviceHash}},
		{"same visitor ID, insufficient components", fingerprintHeaders(visitor, "5.3.0", `{"timezone":"Europe/Rome","platform":"MacIntel"}`), 50, "approved",
			[]detection.Signal{detection.SignalFingerprintID, detection.SignalHTTPHeaders}},
		{"other device", fingerprintHeaders(newVisitor(), "5.3.0", phoneComponents), 0, "approved", nil},
		{"malformed fingerprint", map[string]string{browser.FingerprintHeader: `{"visitorId":`}, 0, "approved", nil},
		{"no fingerprint", nil, 0, "approved", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTransaction(t)
			db := database.DB
			promotion := testdb.Promotion(t, db, true)
			body := `{"code":"` + promotion.Code + `"}`

			a := testdb.Account(t, db)
			if r := redeemWith(t, withHeaders(t, a.ID, fingerprintHeaders(visitor, "5.3.0", laptopComponents)), a.ID, body); r.Status != "approved" {
				t.Fatalf("first redemption %+v", r)
			}
			b := testdb.Account(t, db)
			r := redeemWith(t, withHeaders(t, b.ID, tc.headers), b.ID, body)
			if r.RiskScore != tc.wantScore || r.Status != tc.wantStatus || !equalJSON(t, linkedSignals(t, r), tc.wantSignals) {
				t.Fatalf("score=%d status=%s linked=%s", r.RiskScore, r.Status, r.PotentialLinkedAccounts)
			}
		})
	}
}

// A failed fingerprint keeps the persistent identifier evidence.
func TestRedeemInvalidFingerprintKeepsIdentifiers(t *testing.T) {
	newApp(t) // loads the test configuration (JWT secret) before signing sessions
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	body := `{"code":"` + promotion.Code + `"}`
	device, local := uuid.New(), uuid.New()

	a := testdb.Account(t, db)
	redeemCode(t, newApp(t), newClient(t, a.ID, device, local), promotion.Code)
	b := testdb.Account(t, db)
	c := newClient(t, b.ID, device, uuid.New())
	c.headers = map[string]string{browser.FingerprintHeader: `{"visitorId":"not-hex","version":5,"components":[]}`}
	r := redeemWith(t, c, b.ID, body)
	if r.RiskScore != 87 || r.Status != "pending_review" || !equalJSON(t, linkedSignals(t, r), []detection.Signal{detection.SignalDeviceCookieID}) {
		t.Fatalf("score=%d linked=%s", r.RiskScore, r.PotentialLinkedAccounts)
	}
	if o := r.Observation; o.FingerprintID != nil || o.DeviceHash != nil || o.FingerprintComponents != nil || o.DeviceCookieID == nil {
		t.Fatalf("observation %+v", o)
	}
}

// Behind a trusted proxy the forwarded public address is reliable evidence,
// but a shared IP alone never links accounts. A spoofed X-Forwarded-For from
// an untrusted peer is ignored.
func TestRedeemSharedNetwork(t *testing.T) {
	// In-memory requests come from 0.0.0.0: trust it as the proxy.
	t.Setenv("TRUSTED_PROXIES", "0.0.0.0/32")
	newApp(t)
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	body := `{"code":"` + promotion.Code + `"}`
	shared := map[string]string{fiber.HeaderXForwardedFor: "203.0.113.50"}
	device, local := uuid.New(), uuid.New()

	a := testdb.Account(t, db)
	ca := newClient(t, a.ID, device, local)
	ca.headers = shared
	if r := redeemWith(t, ca, a.ID, body); r.Observation.IPAddress == nil || *r.Observation.IPAddress != "203.0.113.50" {
		t.Fatalf("forwarded address not recorded: %+v", r.Observation.IPAddress)
	}

	// Same IP only: no link.
	b := testdb.Account(t, db)
	if r := redeemWith(t, withHeaders(t, b.ID, shared), b.ID, body); r.RiskScore != 0 || r.Status != "approved" || linkedSignals(t, r) != nil {
		t.Fatalf("IP alone linked: score=%d linked=%s", r.RiskScore, r.PotentialLinkedAccounts)
	}

	// Same IP and cookie: the IP strengthens the link (86.7 -> 88.8).
	c := testdb.Account(t, db)
	cc := newClient(t, c.ID, device, uuid.New())
	cc.headers = shared
	r := redeemWith(t, cc, c.ID, body)
	if r.RiskScore != 89 || !equalJSON(t, linkedSignals(t, r), []detection.Signal{detection.SignalDeviceCookieID, detection.SignalIPAddress}) {
		t.Fatalf("score=%d linked=%s", r.RiskScore, r.PotentialLinkedAccounts)
	}

	// Without trusted proxies the header is client-controlled: ignored.
	t.Setenv("TRUSTED_PROXIES", "")
	newApp(t)
	d := testdb.Account(t, db)
	if r := redeemWith(t, withHeaders(t, d.ID, shared), d.ID, body); r.Observation.IPAddress != nil {
		t.Fatalf("spoofed header recorded: %v", *r.Observation.IPAddress)
	}
}

// Normalized addresses link accounts (40, below the threshold alone);
// unrelated addresses do not. Each case uses a unique postal code, so
// committed synthetic data (e.g. E2E runs) never matches.
func TestRedeemAddressCorrelation(t *testing.T) {
	newApp(t) // loads the test configuration (JWT secret) before signing sessions
	address := func(street, postal, city, country string) string {
		return `{"street":"` + street + `","number":"5","postalCode":"` + postal + `","city":"` + city + `","country":"` + country + `"}`
	}
	cases := []struct {
		name      string
		other     func(postal string) string
		wantScore int
	}{
		{"same address, other spelling", func(p string) string { return address("C.so Buenos Aires", p[:3]+" "+p[3:], "Milan", "IT") }, 40},
		{"same postal code, other street", func(p string) string { return address("Via Padova", p, "Milano", "IT") }, 0},
		{"unrelated address", func(p string) string { return address("Rue de Rivoli", "75001", "Paris", "FR") }, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTransaction(t)
			db := database.DB
			promotion := testdb.Promotion(t, db, true)
			postal := strings.ToUpper(strings.ReplaceAll(uuid.NewString(), "-", "")[:8])
			a, b := testdb.Account(t, db), testdb.Account(t, db)
			redeemWith(t, newClient(t, a.ID, uuid.New(), uuid.New()), a.ID,
				`{"code":"`+promotion.Code+`","address":`+address("Corso Buenos Aires", postal, "Milano", "IT")+`}`)
			r := redeemWith(t, newClient(t, b.ID, uuid.New(), uuid.New()), b.ID, `{"code":"`+promotion.Code+`","address":`+tc.other(postal)+`}`)
			want := []detection.Signal{detection.SignalShippingAddress}
			if tc.wantScore == 0 {
				want = nil
			}
			if r.RiskScore != tc.wantScore || r.Status != "approved" || !equalJSON(t, linkedSignals(t, r), want) {
				t.Fatalf("score=%d linked=%s", r.RiskScore, r.PotentialLinkedAccounts)
			}
		})
	}
}

// Fields that are empty once normalized are rejected before any write.
func TestRedeemRejectsEmptyNormalizedAddress(t *testing.T) {
	app := newApp(t)
	useTransaction(t)
	account := testdb.Account(t, database.DB)
	promotion := testdb.Promotion(t, database.DB, true)
	c := newClient(t, account.ID, uuid.New(), uuid.New())
	valid := map[string]string{"street": "Via Roma", "number": "1", "postalCode": "20133", "city": "Milano", "country": "IT"}

	for _, change := range []struct{ field, value string }{
		{"street", "   "}, {"street", ".,;"}, {"number", "-"}, {"number", " / "},
		{"postalCode", " - "}, {"city", "..."}, {"city", "\t"},
	} {
		address := map[string]string{}
		for k, v := range valid {
			address[k] = v
		}
		address[change.field] = change.value
		encoded, _ := json.Marshal(map[string]any{"code": promotion.Code, "address": address})
		status, body, err := c.send(app, "application/json", string(encoded))
		if err != nil || status != 400 {
			t.Fatalf("%s=%q: status=%d body=%s err=%v", change.field, change.value, status, body, err)
		}
	}
	if n := len(storedRedemptions(t, database.DB, account.ID)); n != 0 {
		t.Fatalf("%d redemptions stored", n)
	}
	if n := countRedeemObservations(t, database.DB, account.ID); n != 0 {
		t.Fatalf("%d observations stored", n)
	}
}
