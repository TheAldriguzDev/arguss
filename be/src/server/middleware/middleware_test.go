package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"argus_be/src/config"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func configure(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{
		"DATABASE_URL": "postgresql://placeholder@localhost/postgres?sslmode=require",
		"JWT_SECRET":   strings.Repeat("s", 32), "PORT": "8080", "APP_ENV": "development",
		"CORS_ORIGINS": "http://localhost:5173", "COOKIE_SECURE": "false", "COOKIE_SAME_SITE": "lax",
	} {
		t.Setenv(key, value)
	}
	if err := config.LoadConfig(); err != nil {
		t.Fatal(err)
	}
}

func TestJWTValidationAndRenewal(t *testing.T) {
	configure(t)
	id := uuid.New()
	cases := []struct {
		name     string
		method   jwt.SigningMethod
		key      string
		identity any
		expiry   any
		missing  bool
		want     int
		renew    bool
	}{
		{"valid", jwt.SigningMethodHS256, config.JWTSecret, id.String(), time.Now().Add(time.Hour).Unix(), false, 200, false},
		{"renew", jwt.SigningMethodHS256, config.JWTSecret, id.String(), time.Now().Add(5 * time.Minute).Unix(), false, 200, true},
		{"missing cookie", jwt.SigningMethodHS256, config.JWTSecret, id.String(), nil, true, 401, false},
		{"missing expiry", jwt.SigningMethodHS256, config.JWTSecret, id.String(), nil, false, 401, false},
		{"expired", jwt.SigningMethodHS256, config.JWTSecret, id.String(), time.Now().Add(-time.Minute).Unix(), false, 401, false},
		{"invalid expiry", jwt.SigningMethodHS256, config.JWTSecret, id.String(), "tomorrow", false, 401, false},
		{"wrong algorithm", jwt.SigningMethodHS512, config.JWTSecret, id.String(), time.Now().Add(time.Hour).Unix(), false, 401, false},
		{"wrong secret", jwt.SigningMethodHS256, strings.Repeat("z", 32), id.String(), time.Now().Add(time.Hour).Unix(), false, 401, false},
		{"invalid identity", jwt.SigningMethodHS256, config.JWTSecret, "invalid", time.Now().Add(time.Minute).Unix(), false, 401, false},
		{"wrong identity type", jwt.SigningMethodHS256, config.JWTSecret, 123, time.Now().Add(time.Minute).Unix(), false, 401, false},
	}
	app := fiber.New(fiber.Config{ErrorHandler: ErrorHandler})
	app.Get("/protected", EnableJWT(), func(c *fiber.Ctx) error {
		if c.Locals("uuid") != id || c.Locals("claims") == nil || c.Locals("user") == nil {
			t.Error("missing validated identity locals")
		}
		return c.SendStatus(200)
	})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			claims := jwt.MapClaims{"userID": tc.identity}
			if tc.expiry != nil {
				claims["exp"] = tc.expiry
			}
			signed, err := jwt.NewWithClaims(tc.method, claims).SignedString([]byte(tc.key))
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if !tc.missing {
				req.AddCookie(&http.Cookie{Name: "argus-id", Value: signed})
			}
			resp, err := app.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("status=%d want=%d", resp.StatusCode, tc.want)
			}
			cookies := resp.Cookies()
			if !tc.renew && len(cookies) != 0 {
				t.Fatal("unexpected renewal, possibly before identity validation")
			}
			if tc.renew {
				if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Path != "/" || cookies[0].SameSite != http.SameSiteLaxMode {
					t.Fatal("incorrect session cookie")
				}
				token, err := jwt.Parse(cookies[0].Value, func(*jwt.Token) (interface{}, error) { return []byte(config.JWTSecret), nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
				if err != nil {
					t.Fatal(err)
				}
				expiry, _ := token.Claims.GetExpirationTime()
				if expiry == nil || time.Until(expiry.Time) < 179*time.Minute || time.Until(expiry.Time) > 181*time.Minute {
					t.Fatal("incorrect renewed lifetime")
				}
			}
		})
	}
}

func TestHealthCORSRecoveryAndRateLimiting(t *testing.T) {
	configure(t)
	healthy := false
	pingCalls := 0
	app := fiber.New(fiber.Config{ErrorHandler: ErrorHandler})
	SetupDefaultMiddlewares(app, func(ctx context.Context) error {
		pingCalls++
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second {
			t.Error("readiness has no bounded deadline")
		}
		if !healthy {
			return errors.New("database unavailable")
		}
		return nil
	})
	app.Get("/panic", func(*fiber.Ctx) error { panic("private internal error") })
	app.Get("/ok", func(c *fiber.Ctx) error { return c.SendStatus(200) })
	check := func(path string, want int) {
		t.Helper()
		resp, err := app.Test(httptest.NewRequest("GET", path, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s status=%d want=%d", path, resp.StatusCode, want)
		}
	}
	check("/isLive", 200)
	if pingCalls != 0 {
		t.Fatal("liveness must not ping database")
	}
	check("/isReady", 503)
	healthy = true
	check("/isReady", 200)
	check("/panic", 500)
	for _, origin := range []string{"http://localhost:5173", "https://untrusted.example"} {
		req := httptest.NewRequest("OPTIONS", "/ok", nil)
		req.Header.Set("Origin", origin)
		req.Header.Set("Access-Control-Request-Method", "GET")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		allowed := resp.Header.Get("Access-Control-Allow-Origin")
		if origin == "http://localhost:5173" && (allowed != origin || resp.Header.Get("Access-Control-Allow-Credentials") != "true") {
			t.Fatal("trusted origin not allowed")
		}
		if origin != "http://localhost:5173" && allowed != "" {
			t.Fatal("untrusted origin allowed")
		}
	}
	for i := 0; i < 300; i++ {
		resp, err := app.Test(httptest.NewRequest("GET", "/ok", nil))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	check("/ok", 429)
	check("/isLive", 200)
	check("/isReady", 200)
}
