package route

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"argus_be/src/config"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestRoutes(t *testing.T) {
	for key, value := range map[string]string{
		"DATABASE_URL": "postgresql://placeholder@localhost/postgres?sslmode=require",
		"JWT_SECRET":   strings.Repeat("r", 32), "PORT": "8080", "APP_ENV": "development",
		"CORS_ORIGINS": "http://localhost:5173", "COOKIE_SECURE": "false", "COOKIE_SAME_SITE": "lax",
	} {
		t.Setenv(key, value)
	}
	if err := config.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{ErrorHandler: middleware.ErrorHandler})
	SetUpRoutes(app)
	app.Use(func(c *fiber.Ctx) error { return fiber.NewError(404, "Not found") })
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"userID": uuid.NewString(), "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(config.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	// cookie: session + browser IDs; ids: browser IDs only;
	// db: the request reaches the database (skipped without one).
	cases := []struct {
		name, method, path, contentType, body string
		cookie, ids, db                       bool
		want                                  int
	}{
		// A trimmed email passes validation; an unknown account is rejected.
		{"login trims email", "POST", "/auth/login", "application/json", `{"email":" missing@argus.test ","password":"secret"}`, false, true, true, 401},
		// A blank password is not trimmed into a missing one.
		{"preserve password spaces", "POST", "/auth/login", "application/json", `{"email":"missing@argus.test","password":" "}`, false, true, true, 401},
		{"bad json", "POST", "/auth/login", "application/json", `{`, false, true, false, 400},
		{"missing password", "POST", "/auth/login", "application/json", `{"email":"user@example.com"}`, false, true, false, 400},
		{"empty email", "POST", "/auth/login", "application/json", `{"email":" ","password":"secret"}`, false, true, false, 400},
		{"wrong content type", "POST", "/auth/login", "text/plain", `{}`, false, true, false, 415},
		{"logout", "POST", "/auth/logout", "", "", true, false, false, 200},
		{"protected redeem", "POST", "/api/redeem", "", "", false, false, false, 401},
		// Reaches the handler, which rejects a non-JSON body before any database access.
		{"redeem requires json", "POST", "/api/redeem", "", "", true, false, false, 415},
		{"unknown route", "GET", "/missing", "", "", false, false, false, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.db {
				useTransaction(t)
			}
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			if tc.cookie {
				req.AddCookie(&http.Cookie{Name: "argus-id", Value: signed})
			}
			// /auth/login and /api require valid browser identifiers.
			if tc.cookie || tc.ids {
				req.AddCookie(&http.Cookie{Name: browser.DeviceCookieName, Value: uuid.NewString()})
				req.Header.Set(browser.LocalIDHeader, uuid.NewString())
			}
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status=%d want=%d", resp.StatusCode, tc.want)
			}
			if tc.want >= 400 {
				var body map[string]any
				if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if _, ok := body["error"].(string); !ok || len(body) != 1 {
					t.Fatalf("inconsistent error: %v", body)
				}
				if len(resp.Cookies()) != 0 {
					t.Fatal("failed request unexpectedly set session cookie")
				}
			}
			if tc.name == "logout" {
				cookies := resp.Cookies()
				if len(cookies) != 1 || cookies[0].Name != "argus-id" || cookies[0].Value != "" || !cookies[0].Expires.Before(time.Now()) || !cookies[0].HttpOnly || cookies[0].Path != "/" {
					t.Fatal("logout failed to expire session cookie")
				}
			}
		})
	}
}
