package route

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"argus_be/src/config"
	"argus_be/src/database"
	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/detection"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// newApp registers the routes with a test configuration.
func newApp(t *testing.T) *fiber.App {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgresql://placeholder@localhost/postgres?sslmode=require")
	t.Setenv("JWT_SECRET", strings.Repeat("d", 32))
	t.Setenv("APP_ENV", "development")
	if err := config.LoadConfig(); err != nil {
		t.Fatal(err)
	}

	app := fiber.New(fiber.Config{ErrorHandler: middleware.ErrorHandler})
	SetUpRoutes(app)
	return app
}

// client is a synthetic browser: a session, its persistent identifiers and
// optional extra request headers (fingerprint, forwarding). Empty fields are
// not sent.
type client struct {
	session, device, local string
	headers                map[string]string
}

// newClient signs in as the account from a browser with the given identifiers.
func newClient(t *testing.T, accountID, device, local uuid.UUID) client {
	t.Helper()
	session, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"userID": accountID.String(), "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte(config.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	return client{session: session, device: device.String(), local: local.String()}
}

// send posts body to /api/redeem. It never calls t.Fatal, so it can run in
// concurrent goroutines.
func (c client) send(app *fiber.App, contentType, body string) (int, []byte, error) {
	req := httptest.NewRequest("POST", "/api/redeem", bytes.NewBufferString(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if c.session != "" {
		req.AddCookie(&http.Cookie{Name: "argus-id", Value: c.session})
	}
	if c.device != "" {
		req.AddCookie(&http.Cookie{Name: browser.DeviceCookieName, Value: c.device})
	}
	if c.local != "" {
		req.Header.Set(browser.LocalIDHeader, c.local)
	}
	for name, value := range c.headers {
		req.Header.Set(name, value)
	}

	resp, err := app.Test(req, -1)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp.StatusCode, data, err
}

// redeemResult is the customer-facing response of a successful request.
type redeemResult struct {
	RedemptionID uuid.UUID `json:"redemptionId"`
	Code         string    `json:"code"`
	Status       string    `json:"status"`
}

// redeemCode redeems the code and checks that the response is 201 and only
// exposes the redemption ID, code and status.
func redeemCode(t *testing.T, app *fiber.App, c client, code string) redeemResult {
	t.Helper()
	status, body, err := c.send(app, "application/json", `{"code":"`+code+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if status != 201 {
		t.Fatalf("status=%d body=%s", status, body)
	}
	return parseRedeemResult(t, body)
}

// parseRedeemResult decodes a response, failing on any unexpected field:
// detection details are allowed only when config.ExposeDetection is set.
func parseRedeemResult(t *testing.T, body []byte) redeemResult {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatalf("invalid JSON %s: %v", body, err)
	}
	_, hasDetection := fields["detection"]
	if hasDetection != config.ExposeDetection || len(fields) != 3+boolToInt(hasDetection) {
		t.Fatalf("unexpected response fields (expose detection=%v): %s", config.ExposeDetection, body)
	}
	var result redeemResult
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	return result
}

// storedRedemptions returns the account's redemptions with their observations.
func storedRedemptions(t *testing.T, db *gorm.DB, accountID uuid.UUID) []models.Redemption {
	t.Helper()
	var redemptions []models.Redemption
	if err := db.Preload("Observation").Where("account_id = ?", accountID).Find(&redemptions).Error; err != nil {
		t.Fatal(err)
	}
	return redemptions
}

// countRedeemObservations counts the account's redeem observations.
func countRedeemObservations(t *testing.T, db *gorm.DB, accountID uuid.UUID) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&models.Observation{}).Where("account_id = ? AND event_type = 'redeem'", accountID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

// decodeAssessment returns the stored reasons and linked accounts.
func decodeAssessment(t *testing.T, r models.Redemption) ([]detection.Reason, []detection.LinkedAccount) {
	t.Helper()
	var reasons []detection.Reason
	var linked []detection.LinkedAccount
	if err := json.Unmarshal(r.Reasons, &reasons); err != nil {
		t.Fatalf("reasons %s: %v", r.Reasons, err)
	}
	if err := json.Unmarshal(r.PotentialLinkedAccounts, &linked); err != nil {
		t.Fatalf("linked accounts %s: %v", r.PotentialLinkedAccounts, err)
	}
	// Every stored linked account explains its correlation score with the
	// scoring policy; the breakdown values are checked by the engine tests,
	// so it is removed before comparing the rest.
	for i, account := range linked {
		if account.Correlation == nil || account.Correlation.Policy != detection.ScoringPolicyVersion ||
			int(math.Round(account.Correlation.Score)) != account.CorrelationScore {
			t.Fatalf("linked account %d without a valid correlation breakdown: %s", i, r.PotentialLinkedAccounts)
		}
		linked[i].Correlation = nil
	}
	return reasons, linked
}

// checkObservation verifies that the redemption references its own redeem
// observation, recorded for the same account with the client's identifiers.
func checkObservation(t *testing.T, r models.Redemption, c client) {
	t.Helper()
	o := r.Observation
	if o == nil || o.ID != r.ObservationID || o.AccountID != r.AccountID || o.EventType != "redeem" {
		t.Fatalf("wrong observation %+v for redemption %+v", o, r)
	}
	if o.DeviceCookieID == nil || o.DeviceCookieID.String() != c.device || o.LocalStorageID == nil || o.LocalStorageID.String() != c.local {
		t.Fatalf("observation identifiers %v/%v, want %s/%s", o.DeviceCookieID, o.LocalStorageID, c.device, c.local)
	}
}

func TestRedeemRequiresSessionAndIdentifiers(t *testing.T) {
	app := newApp(t)
	valid := newClient(t, uuid.New(), uuid.New(), uuid.New())

	cases := []struct {
		name   string
		client client
		want   int
	}{
		{"no session", client{device: valid.device, local: valid.local}, 401},
		{"invalid session", client{session: "not-a-jwt", device: valid.device, local: valid.local}, 401},
		{"no identifiers", client{session: valid.session}, 400},
		{"invalid device cookie", client{session: valid.session, device: "not-a-uuid", local: valid.local}, 400},
		{"invalid local storage ID", client{session: valid.session, device: valid.device, local: strings.ToUpper(valid.local)}, 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body, err := tc.client.send(app, "application/json", `{"code":"WELCOME20"}`)
			if err != nil {
				t.Fatal(err)
			}
			if status != tc.want {
				t.Fatalf("status=%d want=%d body=%s", status, tc.want, body)
			}
		})
	}
}

func TestRedeemRejectsInvalidRequests(t *testing.T) {
	app := newApp(t)
	useTransaction(t)
	account := testdb.Account(t, database.DB)
	inactive := testdb.Promotion(t, database.DB, false)
	c := newClient(t, account.ID, uuid.New(), uuid.New())

	cases := []struct {
		name, contentType, body string
		want                    int
	}{
		{"wrong content type", "text/plain", `{"code":"WELCOME20"}`, 415},
		{"bad json", "application/json", `{`, 400},
		{"missing code", "application/json", `{}`, 400},
		{"blank code", "application/json", `{"code":"   "}`, 400},
		{"code too long", "application/json", `{"code":"` + strings.Repeat("A", 65) + `"}`, 400},
		{"incomplete address", "application/json", `{"code":"WELCOME20","address":{"street":"Via Roma"}}`, 400},
		{"invalid country", "application/json", `{"code":"WELCOME20","address":{"street":"Via Roma","number":"1","postalCode":"20133","city":"Milano","country":"Italy"}}`, 400},
		{"unknown code", "application/json", `{"code":"MISSING-` + uuid.NewString() + `"}`, 404},
		{"inactive code", "application/json", `{"code":"` + inactive.Code + `"}`, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, body, err := c.send(app, tc.contentType, tc.body)
			if err != nil {
				t.Fatal(err)
			}
			if status != tc.want {
				t.Fatalf("status=%d want=%d body=%s", status, tc.want, body)
			}
		})
	}

	// Request validation errors are not redemption attempts: nothing is stored.
	if n := len(storedRedemptions(t, database.DB, account.ID)); n != 0 {
		t.Fatalf("%d redemptions stored for invalid requests", n)
	}
	if n := countRedeemObservations(t, database.DB, account.ID); n != 0 {
		t.Fatalf("%d observations stored for invalid requests", n)
	}
}

// Account A redeems first; account B then redeems from a browser sharing
// some of A's identifiers. In-memory test requests come from 0.0.0.0, which is
// not a reliable client address, so no IP evidence is recorded: a single
// identifier scores 80 (95 = 80 + 15 before the network metadata fix).
// TestRedeemSharedNetwork covers reliable IP evidence behind a trusted proxy.
func TestRedeemPersistsAssessment(t *testing.T) {
	app := newApp(t)
	device, local := uuid.New(), uuid.New()
	both := []detection.Signal{detection.SignalDeviceCookieID, detection.SignalLocalStorageID}

	cases := []struct {
		name          string
		device, local uuid.UUID
		wantScore     int
		wantStatus    string
		wantSignals   []detection.Signal
	}{
		{"unrelated browser", uuid.New(), uuid.New(), 0, "approved", nil},
		// Weighted model: both identifiers 97.1, one identifier 86.7 (were 100 and 80).
		{"both identifiers preserved", device, local, 97, "pending_review", both},
		{"cookie deleted", uuid.New(), local, 87, "pending_review", []detection.Signal{detection.SignalLocalStorageID}},
		{"local storage deleted", device, uuid.New(), 87, "pending_review", []detection.Signal{detection.SignalDeviceCookieID}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTransaction(t)
			db := database.DB
			promotion := testdb.Promotion(t, db, true)

			// A signs up and redeems.
			a := testdb.Account(t, db)
			testdb.Observation(t, db, a.ID, "signup", &device, &local)
			clientA := newClient(t, a.ID, device, local)
			if res := redeemCode(t, app, clientA, promotion.Code); res.Status != "approved" {
				t.Fatalf("first redemption: %+v", res)
			}

			// B signs up and redeems from the (partially) same browser.
			b := testdb.Account(t, db)
			testdb.Observation(t, db, b.ID, "signup", &tc.device, &tc.local)
			clientB := newClient(t, b.ID, tc.device, tc.local)
			status, body, err := clientB.send(app, "application/json", `{"code":"`+promotion.Code+`"}`)
			if err != nil || status != 201 {
				t.Fatalf("status=%d err=%v body=%s", status, err, body)
			}
			res := parseRedeemResult(t, body)
			if res.Status != tc.wantStatus || res.Code != promotion.Code {
				t.Fatalf("response %+v, want status %s", res, tc.wantStatus)
			}

			// The stored redemption holds the full assessment.
			stored := storedRedemptions(t, db, b.ID)
			if len(stored) != 1 || stored[0].ID != res.RedemptionID {
				t.Fatalf("stored %+v", stored)
			}
			r := stored[0]
			checkObservation(t, r, clientB)
			if r.RiskScore != tc.wantScore || r.Status != tc.wantStatus || r.PromotionID != promotion.ID {
				t.Fatalf("stored score=%d status=%s, want %d %s", r.RiskScore, r.Status, tc.wantScore, tc.wantStatus)
			}

			reasons, linked := decodeAssessment(t, r)
			if tc.wantSignals == nil {
				if len(reasons) != 0 || len(linked) != 0 {
					t.Fatalf("unexpected evidence: reasons=%s linked=%s", r.Reasons, r.PotentialLinkedAccounts)
				}
				return
			}
			wantLinked := []detection.LinkedAccount{{AccountID: a.ID, CorrelationType: detection.CorrelationDirect,
				Depth: 1, MatchingSignals: tc.wantSignals, Path: []uuid.UUID{b.ID, a.ID}, CorrelationScore: tc.wantScore,
				PreviousRedemptionStatus: detection.StatusApproved, StatusWeight: 1, RiskContribution: tc.wantScore}}
			if !equalJSON(t, linked, wantLinked) {
				t.Fatalf("linked %s", r.PotentialLinkedAccounts)
			}
			if len(reasons) != 1 || reasons[0].Code != detection.ReasonLinkedAccountPreviousRedemption ||
				reasons[0].MatchedAccountID == nil || *reasons[0].MatchedAccountID != a.ID || !equalJSON(t, reasons[0].MatchingSignals, tc.wantSignals) {
				t.Fatalf("reasons %s", r.Reasons)
			}
		})
	}
}

// Account A used two browsers: B redeemed from the first, C redeems from the
// second. C is linked to A directly and to B indirectly, through A.
func TestRedeemIndirectCorrelation(t *testing.T) {
	app := newApp(t)
	device1, local1, device2, local2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	both := []detection.Signal{detection.SignalDeviceCookieID, detection.SignalLocalStorageID}

	cases := []struct {
		name        string
		aRedeems    bool
		wantScore   int
		wantStatus  string
		wantReasons []string
	}{
		// Intentional change: C -> A -> B scores 0.9 * min(100, 100) = 90
		// (a fixed 50 before) and is sent to review.
		{"indirect account redeemed", false, 90, "pending_review",
			[]string{detection.ReasonIndirectLinkedAccountRedemption}},
		// A (97.1) plus the multiplicity bonus of B (90), capped at 100.
		{"direct and indirect accounts redeemed", true, 100, "pending_review",
			[]string{detection.ReasonLinkedAccountPreviousRedemption, detection.ReasonIndirectLinkedAccountRedemption,
				detection.ReasonMultipleLinkedAccounts}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useTransaction(t)
			db := database.DB
			promotion := testdb.Promotion(t, db, true)
			a, b, c := testdb.Account(t, db), testdb.Account(t, db), testdb.Account(t, db)

			// Browser 1: A and B sign up, B redeems.
			testdb.Observation(t, db, a.ID, "signup", &device1, &local1)
			testdb.Observation(t, db, b.ID, "signup", &device1, &local1)
			if res := redeemCode(t, app, newClient(t, b.ID, device1, local1), promotion.Code); res.Status != "approved" {
				t.Fatalf("B: %+v", res)
			}
			// Browser 2: A logs in (and may redeem), C signs up and redeems.
			testdb.Observation(t, db, a.ID, "login", &device2, &local2)
			if tc.aRedeems {
				if res := redeemCode(t, app, newClient(t, a.ID, device2, local2), promotion.Code); res.Status != "approved" {
					t.Fatalf("A: %+v", res)
				}
			}
			testdb.Observation(t, db, c.ID, "signup", &device2, &local2)
			res := redeemCode(t, app, newClient(t, c.ID, device2, local2), promotion.Code)

			r := storedRedemptions(t, db, c.ID)[0]
			if res.Status != tc.wantStatus || r.Status != tc.wantStatus || r.RiskScore != tc.wantScore {
				t.Fatalf("response %+v, stored score=%d status=%s", res, r.RiskScore, r.Status)
			}
			reasons, linked := decodeAssessment(t, r)
			aStatus, aWeight, aContribution, aSignals := detection.StatusNone, 0.0, 0, both
			if tc.aRedeems {
				// A's redemption shares no IP evidence with C's: in-memory test
				// requests come from 0.0.0.0, not a reliable client address
				// (ip_address was listed here before the network metadata fix).
				aStatus, aWeight, aContribution = detection.StatusApproved, 1, 97
			}
			wantLinked := []detection.LinkedAccount{
				{AccountID: a.ID, CorrelationType: detection.CorrelationDirect, Depth: 1, MatchingSignals: aSignals, Path: []uuid.UUID{c.ID, a.ID},
					CorrelationScore: 97, PreviousRedemptionStatus: aStatus, StatusWeight: aWeight, RiskContribution: aContribution},
				{AccountID: b.ID, CorrelationType: detection.CorrelationIndirect, Depth: 2, MatchingSignals: []detection.Signal{},
					Path: []uuid.UUID{c.ID, a.ID, b.ID}, PathEvidence: []detection.PathStep{
						{FromAccountID: c.ID, ToAccountID: a.ID, MatchingSignals: aSignals, Score: 100},
						{FromAccountID: a.ID, ToAccountID: b.ID, MatchingSignals: both, Score: 100},
					}, PathScore: 90, CorrelationScore: 90,
					PreviousRedemptionStatus: detection.StatusApproved, StatusWeight: 1, RiskContribution: 90},
			}
			if !equalJSON(t, linked, wantLinked) {
				t.Fatalf("linked %s", r.PotentialLinkedAccounts)
			}
			if len(reasons) != len(tc.wantReasons) {
				t.Fatalf("reasons %s", r.Reasons)
			}
			for i, code := range tc.wantReasons {
				if reasons[i].Code != code {
					t.Fatalf("reasons %s", r.Reasons)
				}
			}
			last := reasons[slices.IndexFunc(reasons, func(r detection.Reason) bool {
				return r.Code == detection.ReasonIndirectLinkedAccountRedemption
			})]
			if *last.MatchedAccountID != b.ID || last.Depth != 2 || !equalJSON(t, last.Path, []uuid.UUID{c.ID, a.ID, b.ID}) || last.MatchingSignals != nil {
				t.Fatalf("indirect reason %s", r.Reasons)
			}
		})
	}
}

// Linked accounts without previous redemptions are recorded but add no risk.
func TestRedeemLinkedAccountsWithoutRedemptions(t *testing.T) {
	app := newApp(t)
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	device, local := uuid.New(), uuid.New()

	var accounts []uuid.UUID
	for range 3 {
		account := testdb.Account(t, db)
		testdb.Observation(t, db, account.ID, "signup", &device, &local)
		accounts = append(accounts, account.ID)
	}

	c := newClient(t, accounts[2], device, local)
	if res := redeemCode(t, app, c, promotion.Code); res.Status != "approved" {
		t.Fatalf("response %+v", res)
	}

	r := storedRedemptions(t, db, accounts[2])[0]
	reasons, linked := decodeAssessment(t, r)
	if r.RiskScore != 0 || len(reasons) != 0 || len(linked) != 2 {
		t.Fatalf("score=%d reasons=%s linked=%s", r.RiskScore, r.Reasons, r.PotentialLinkedAccounts)
	}
	for _, l := range linked {
		if l.AccountID != accounts[0] && l.AccountID != accounts[1] || len(l.MatchingSignals) != 2 {
			t.Fatalf("linked %s", r.PotentialLinkedAccounts)
		}
	}
}

func TestRedeemDuplicate(t *testing.T) {
	app := newApp(t)
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	account := testdb.Account(t, db)
	c := newClient(t, account.ID, uuid.New(), uuid.New())

	first := redeemCode(t, app, c, promotion.Code)
	second := redeemCode(t, app, c, promotion.Code)
	if first.Status != "approved" || second.Status != "denied" || first.RedemptionID == second.RedemptionID {
		t.Fatalf("first=%+v second=%+v", first, second)
	}

	// Both attempts are stored, each with its own observation; one is approved.
	stored := storedRedemptions(t, db, account.ID)
	if len(stored) != 2 || stored[0].ObservationID == stored[1].ObservationID {
		t.Fatalf("stored %+v", stored)
	}
	for _, r := range stored {
		checkObservation(t, r, c)
		if r.ID != second.RedemptionID {
			continue
		}
		reasons, _ := decodeAssessment(t, r)
		if r.Status != "denied" || len(reasons) != 1 || reasons[0].Code != detection.ReasonDuplicateRedemption {
			t.Fatalf("denied redemption: status=%s reasons=%s", r.Status, r.Reasons)
		}
	}
}

// A failure while storing the redemption must also discard its observation.
func TestRedeemRollsBackOnPersistenceFailure(t *testing.T) {
	app := newApp(t)
	useTransaction(t)
	db := database.DB
	promotion := testdb.Promotion(t, db, true)
	account := testdb.Account(t, db)

	const callback = "test:fail_redemption"
	err := db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "redemptions" {
			tx.AddError(errors.New("simulated redemption failure"))
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Callback().Create().Remove(callback) })

	c := newClient(t, account.ID, uuid.New(), uuid.New())
	status, body, err := c.send(app, "application/json", `{"code":"`+promotion.Code+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	if status != 500 || string(body) != `{"error":"Internal Server Error"}` {
		t.Fatalf("status=%d body=%s", status, body)
	}
	if n := countRedeemObservations(t, db, account.ID); n != 0 {
		t.Fatalf("observation not rolled back: %d stored", n)
	}
}

// A valid session for a deleted account cannot redeem.
func TestRedeemDeletedAccount(t *testing.T) {
	app := newApp(t)
	useTransaction(t)
	promotion := testdb.Promotion(t, database.DB, true)

	c := newClient(t, uuid.New(), uuid.New(), uuid.New())
	status, body, err := c.send(app, "application/json", `{"code":"`+promotion.Code+`"}`)
	if err != nil || status != 401 {
		t.Fatalf("status=%d err=%v body=%s", status, err, body)
	}
}

// boolToInt returns 1 for true, 0 for false.
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// The honeypage receives the detection details in development only.
func TestRedeemDetectionVisibility(t *testing.T) {
	cases := []struct {
		env    string
		expose bool
	}{{"development", true}, {"production", false}}

	for _, tc := range cases {
		t.Run(tc.env, func(t *testing.T) {
			app := newApp(t)
			if tc.env == "production" {
				t.Setenv("APP_ENV", "production")
				t.Setenv("CORS_ORIGINS", "https://argus.test")
				if err := config.LoadConfig(); err != nil {
					t.Fatal(err)
				}
			}
			if config.ExposeDetection != tc.expose {
				t.Fatalf("ExposeDetection=%v want %v", config.ExposeDetection, tc.expose)
			}

			// A redeems, then B redeems from the same browser.
			useTransaction(t)
			db := database.DB
			promotion := testdb.Promotion(t, db, true)
			device, local := uuid.New(), uuid.New()
			a, b := testdb.Account(t, db), testdb.Account(t, db)
			testdb.Observation(t, db, a.ID, "signup", &device, &local)
			testdb.Observation(t, db, b.ID, "signup", &device, &local)
			redeemCode(t, app, newClient(t, a.ID, device, local), promotion.Code)

			status, body, err := newClient(t, b.ID, device, local).send(app, "application/json", `{"code":"`+promotion.Code+`"}`)
			if err != nil || status != 201 {
				t.Fatalf("status=%d err=%v body=%s", status, err, body)
			}
			parseRedeemResult(t, body) // checks which fields are present
			if !tc.expose {
				if bytes.Contains(body, []byte(a.ID.String())) || bytes.Contains(body, []byte(a.Email)) {
					t.Fatalf("production response exposes the linked account: %s", body)
				}
				return
			}

			var res struct {
				Detection struct {
					RiskScore               int                `json:"riskScore"`
					Reasons                 []detection.Reason `json:"reasons"`
					PotentialLinkedAccounts []struct {
						AccountID       uuid.UUID          `json:"accountId"`
						Email           string             `json:"email"`
						MatchingSignals []detection.Signal `json:"matchingSignals"`
					} `json:"potentialLinkedAccounts"`
				} `json:"detection"`
			}
			if err := json.Unmarshal(body, &res); err != nil {
				t.Fatal(err)
			}
			d := res.Detection
			if d.RiskScore != 97 || len(d.Reasons) != 1 || len(d.PotentialLinkedAccounts) != 1 {
				t.Fatalf("detection %s", body)
			}
			l := d.PotentialLinkedAccounts[0]
			// Both identifiers; no IP evidence from in-memory requests (was 3 signals).
			if l.AccountID != a.ID || l.Email != a.Email || len(l.MatchingSignals) != 2 ||
				d.Reasons[0].MatchedAccountID == nil || *d.Reasons[0].MatchedAccountID != a.ID {
				t.Fatalf("detection %s", body)
			}
		})
	}
}

// equalJSON compares two values through their JSON encoding.
func equalJSON(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(x, y)
}

// committedFixture creates a committed active promotion and accounts that
// sign up from browsers with the given identifiers. Every record created by
// the test, including its redemptions, is deleted when it ends.
func committedFixture(t *testing.T, identifiers [][2]uuid.UUID) (models.Promotion, []uuid.UUID) {
	t.Helper()
	db := testdb.Connect(t)
	promotion := testdb.Promotion(t, db, true)

	var accounts []uuid.UUID
	t.Cleanup(func() {
		for _, query := range []string{
			"DELETE FROM redemptions WHERE promotion_id = @promotion OR account_id IN @accounts",
			"DELETE FROM observations WHERE account_id IN @accounts",
			"DELETE FROM accounts WHERE id IN @accounts",
			"DELETE FROM promotions WHERE id = @promotion",
		} {
			args := map[string]any{"promotion": promotion.ID, "accounts": append(accounts, uuid.Nil)}
			if err := db.Exec(query, args).Error; err != nil {
				t.Errorf("cleanup %q: %v", query, err)
			}
		}
	})

	for _, ids := range identifiers {
		account := testdb.Account(t, db)
		accounts = append(accounts, account.ID)
		testdb.Observation(t, db, account.ID, "signup", &ids[0], &ids[1])
	}
	return promotion, accounts
}

// redeemConcurrently sends all the requests at the same time and returns the
// resulting statuses.
func redeemConcurrently(t *testing.T, app *fiber.App, clients []client, code string) []string {
	t.Helper()
	statuses := make([]string, len(clients))
	errs := make([]error, len(clients))

	var wg sync.WaitGroup
	for i, c := range clients {
		wg.Go(func() {
			status, body, err := c.send(app, "application/json", `{"code":"`+code+`"}`)
			if err == nil && status != 201 {
				err = fmt.Errorf("status %d: %s", status, body)
			}
			var res redeemResult
			if err == nil {
				err = json.Unmarshal(body, &res)
			}
			statuses[i], errs[i] = res.Status, err
		})
	}
	wg.Wait()

	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	return statuses
}

// count returns how many times value appears in values.
func count(values []string, value string) int {
	n := 0
	for _, v := range values {
		if v == value {
			n++
		}
	}
	return n
}

// Concurrent attempts by one account: exactly one can be approved.
func TestRedeemConcurrentSameAccount(t *testing.T) {
	app := newApp(t)
	device, local := uuid.New(), uuid.New()
	promotion, accounts := committedFixture(t, [][2]uuid.UUID{{device, local}})

	c := newClient(t, accounts[0], device, local)
	statuses := redeemConcurrently(t, app, []client{c, c, c}, promotion.Code)
	if count(statuses, "approved") != 1 || count(statuses, "denied") != 2 {
		t.Fatalf("statuses %v, want one approved and two denied", statuses)
	}

	stored := storedRedemptions(t, testdb.Connect(t), accounts[0])
	approved := 0
	for _, r := range stored {
		checkObservation(t, r, c)
		if r.Status == "approved" {
			approved++
		}
	}
	if len(stored) != 3 || approved != 1 {
		t.Fatalf("stored %d redemptions with %d approved", len(stored), approved)
	}
}

// Concurrent attempts by two accounts sharing both identifiers: the attempts
// are serialized, so the second one sees the first approval.
func TestRedeemConcurrentSharedIdentifiers(t *testing.T) {
	app := newApp(t)
	device, local := uuid.New(), uuid.New()
	promotion, accounts := committedFixture(t, [][2]uuid.UUID{{device, local}, {device, local}})

	clients := []client{newClient(t, accounts[0], device, local), newClient(t, accounts[1], device, local)}
	statuses := redeemConcurrently(t, app, clients, promotion.Code)
	if count(statuses, "approved") != 1 || count(statuses, "pending_review") != 1 {
		t.Fatalf("statuses %v, want one approved and one pending_review", statuses)
	}

	db := testdb.Connect(t)
	for i, account := range accounts {
		r := storedRedemptions(t, db, account)[0]
		if r.Status != "pending_review" {
			continue
		}
		_, linked := decodeAssessment(t, r)
		other := accounts[1-i]
		if r.RiskScore != 97 || len(linked) != 1 || linked[0].AccountID != other {
			t.Fatalf("pending redemption score=%d linked=%s", r.RiskScore, r.PotentialLinkedAccounts)
		}
	}
}
