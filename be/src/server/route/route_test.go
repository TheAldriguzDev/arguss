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
	cases := []struct {
		name, method, path, contentType, body string
		cookie                                bool
		want                                  int
	}{
		{"login placeholder", "POST", "/auth/login", "application/json", `{"email":" user@example.com ","password":"secret"}`, false, 501},
		{"preserve password spaces", "POST", "/auth/login", "application/json", `{"email":"user@example.com","password":" "}`, false, 501},
		{"bad json", "POST", "/auth/login", "application/json", `{`, false, 400},
		{"missing password", "POST", "/auth/login", "application/json", `{"email":"user@example.com"}`, false, 400},
		{"empty email", "POST", "/auth/login", "application/json", `{"email":" ","password":"secret"}`, false, 400},
		{"wrong content type", "POST", "/auth/login", "text/plain", `{}`, false, 415},
		{"logout", "POST", "/auth/logout", "", "", true, 200},
		{"protected redeem", "POST", "/api/redeem", "", "", false, 401},
		{"redeem placeholder", "POST", "/api/redeem", "", "", true, 501},
		{"unknown route", "GET", "/missing", "", "", false, 404},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewBufferString(tc.body))
			if tc.contentType != "" {
				req.Header.Set("Content-Type", tc.contentType)
			}
			if tc.cookie {
				req.AddCookie(&http.Cookie{Name: "argus-id", Value: signed})
				// /api also requires valid browser identifiers.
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
