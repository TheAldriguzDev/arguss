package route

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"argus_be/src/config"
	"argus_be/src/database"
	"argus_be/src/database/models"
	"argus_be/src/database/testdb"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// promotionsRequest calls GET /api/promotions with or without a session
// and browser identifiers.
func promotionsRequest(t *testing.T, session, ids bool) (int, []byte) {
	t.Helper()
	for key, value := range map[string]string{
		"DATABASE_URL": "postgresql://placeholder@localhost/postgres?sslmode=require",
		"JWT_SECRET":   strings.Repeat("p", 32), "APP_ENV": "development",
	} {
		t.Setenv(key, value)
	}
	if err := config.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{ErrorHandler: middleware.ErrorHandler})
	SetUpRoutes(app)

	req := httptest.NewRequest("GET", "/api/promotions", nil)
	if session {
		signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"userID": uuid.NewString(), "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(config.JWTSecret))
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(&http.Cookie{Name: "argus-id", Value: signed})
	}
	if ids {
		req.AddCookie(&http.Cookie{Name: browser.DeviceCookieName, Value: uuid.NewString()})
		req.Header.Set(browser.LocalIDHeader, uuid.NewString())
	}

	resp, err := app.Test(req, 10000)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

// useTransaction makes the handlers query a rolled-back transaction.
func useTransaction(t *testing.T) {
	t.Helper()
	tx := testdb.Begin(t)
	original := database.DB
	database.DB = tx
	t.Cleanup(func() { database.DB = original })
}

// The endpoint is rejected before any database access without credentials.
func TestPromotionsRequiresSessionAndIdentifiers(t *testing.T) {
	cases := []struct {
		name         string
		session, ids bool
		want         int
	}{
		{"no session", false, true, 401},
		{"no session nor ids", false, false, 401},
		{"no ids", true, false, 400},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if status, body := promotionsRequest(t, tc.session, tc.ids); status != tc.want {
				t.Fatalf("status=%d want=%d body=%s", status, tc.want, body)
			}
		})
	}
}

// Reads the real promotions: WELCOME20 is active in Supabase.
func TestPromotionsReturnsActivePromotions(t *testing.T) {
	useTransaction(t)

	status, body := promotionsRequest(t, true, true)
	if status != 200 {
		t.Fatalf("status=%d body=%s", status, body)
	}
	var promotions []models.Promotion
	if err := json.Unmarshal(body, &promotions); err != nil {
		t.Fatalf("invalid JSON array %s: %v", body, err)
	}

	found := false
	for _, p := range promotions {
		if p.Active == nil || !*p.Active {
			t.Fatalf("inactive promotion returned: %s", body)
		}
		found = found || p.Code == "WELCOME20"
	}
	if !found {
		t.Fatalf("WELCOME20 not returned: %s", body)
	}
}

func TestPromotionsEmptyArray(t *testing.T) {
	useTransaction(t)
	// Rolled back at the end of the test.
	if err := database.DB.Exec("UPDATE promotions SET active = false").Error; err != nil {
		t.Fatal(err)
	}

	status, body := promotionsRequest(t, true, true)
	if status != 200 || string(body) != "[]" {
		t.Fatalf("status=%d body=%s, want 200 []", status, body)
	}
}
