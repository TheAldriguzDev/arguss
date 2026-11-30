package route

import (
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

// TestBrowserIdentificationRoutes checks which routes require browser
// identifiers. Requests without them must be rejected before any handler
// (and therefore before any database access) runs.
func TestBrowserIdentificationRoutes(t *testing.T) {
	for key, value := range map[string]string{
		"DATABASE_URL": "postgresql://placeholder@localhost/postgres?sslmode=require",
		"JWT_SECRET":   strings.Repeat("b", 32), "APP_ENV": "development",
	} {
		t.Setenv(key, value)
	}
	if err := config.LoadConfig(); err != nil {
		t.Fatal(err)
	}
	app := fiber.New(fiber.Config{ErrorHandler: middleware.ErrorHandler})
	SetUpRoutes(app)
	session, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"userID": uuid.NewString(), "exp": time.Now().Add(time.Hour).Unix()}).SignedString([]byte(config.JWTSecret))
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, path   string
		session, ids bool
		want         int
	}{
		{"signup requires ids", "/auth/signup", false, false, 400},
		{"login requires ids", "/auth/login", false, false, 400},
		{"logout without ids", "/auth/logout", false, false, 200},
		{"init without ids", "/browser/init", false, false, 200},
		{"api requires session first", "/api/redeem", false, true, 401},
		{"api requires ids", "/api/redeem", true, false, 400},
		// Reaches the handler, which rejects the missing JSON body.
		{"api with session and ids", "/api/redeem", true, true, 415},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", tc.path, nil)
			if tc.session {
				req.AddCookie(&http.Cookie{Name: "argus-id", Value: session})
			}
			if tc.ids {
				req.AddCookie(&http.Cookie{Name: browser.DeviceCookieName, Value: uuid.NewString()})
				req.Header.Set(browser.LocalIDHeader, uuid.NewString())
			}
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != tc.want {
				t.Fatalf("status=%d want=%d", resp.StatusCode, tc.want)
			}
		})
	}
}
