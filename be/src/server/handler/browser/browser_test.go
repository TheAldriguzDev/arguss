package browser

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

func TestParseID(t *testing.T) {
	valid := uuid.NewString()
	cases := []struct {
		name, value string
		ok          bool
	}{
		{"valid v4", valid, true},
		{"empty", "", false},
		{"garbage", "not-a-uuid", false},
		{"nil uuid", uuid.Nil.String(), false},
		{"version 1", uuid.Must(uuid.NewUUID()).String(), false},
		{"uppercase", strings.ToUpper(valid), false},
		{"urn form", "urn:uuid:" + valid, false},
		{"braces", "{" + valid + "}", false},
		{"no hyphens", strings.ReplaceAll(valid, "-", ""), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id := ParseID(tc.value)
			if (id != nil) != tc.ok {
				t.Fatalf("ParseID(%q) = %v, want ok=%v", tc.value, id, tc.ok)
			}
			if tc.ok && id.String() != tc.value {
				t.Fatalf("identifier changed: %v", id)
			}
		})
	}
}

// initRequest calls /browser/init without a body, sending the given device
// cookie and local ID header when not empty. It returns the device cookie set
// by the response (if any) and the returned local storage ID.
func initRequest(t *testing.T, deviceID, localID string) (*http.Cookie, string) {
	t.Helper()
	app := fiber.New()
	app.Post("/browser/init", Init)

	req := httptest.NewRequest("POST", "/browser/init", nil)
	if deviceID != "" {
		req.AddCookie(&http.Cookie{Name: DeviceCookieName, Value: deviceID})
	}
	if localID != "" {
		req.Header.Set(LocalIDHeader, localID)
	}

	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status=%d want=200", resp.StatusCode)
	}

	var data map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		t.Fatal(err)
	}
	if len(data) != 1 {
		t.Fatalf("unexpected response fields: %v", data)
	}
	got, _ := data["localStorageId"].(string)
	if ParseID(got) == nil {
		t.Fatalf("invalid localStorageId: %v", data["localStorageId"])
	}

	cookies := resp.Cookies()
	if len(cookies) > 1 {
		t.Fatalf("unexpected cookies: %v", cookies)
	}
	if len(cookies) == 1 {
		return cookies[0], got
	}
	return nil, got
}

func TestInitFirstVisitWithoutBody(t *testing.T) {
	cookie, localID := initRequest(t, "", "")
	if cookie == nil || cookie.Name != DeviceCookieName || ParseID(cookie.Value) == nil {
		t.Fatalf("missing device cookie: %v", cookie)
	}
	if !cookie.HttpOnly || cookie.Path != "/" || cookie.Domain != "" || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("wrong cookie attributes: %+v", cookie)
	}
	if lifetime := time.Until(cookie.Expires); lifetime < 364*24*time.Hour || lifetime > deviceCookieLifetime {
		t.Fatalf("wrong cookie lifetime: %v", lifetime)
	}
	if cookie.Value == localID {
		t.Fatal("identifiers must be independent")
	}
}

func TestInitPreservesHeaderAndCookie(t *testing.T) {
	deviceID, localID := uuid.NewString(), uuid.NewString()
	cookie, got := initRequest(t, deviceID, localID)
	if cookie != nil {
		t.Fatalf("valid device cookie was replaced: %v", cookie)
	}
	if got != localID {
		t.Fatalf("local storage ID changed: %s != %s", got, localID)
	}
}

func TestInitReplacesOnlyInvalidIdentifiers(t *testing.T) {
	deviceID, localID := uuid.NewString(), uuid.NewString()

	// Cookie deleted: new cookie, local ID from the header preserved.
	cookie, got := initRequest(t, "", localID)
	if cookie == nil || cookie.Value == localID || got != localID {
		t.Fatalf("cookie=%v local=%s", cookie, got)
	}

	// Local storage cleared: new local ID, cookie preserved.
	cookie, got = initRequest(t, deviceID, "")
	if cookie != nil || got == deviceID {
		t.Fatalf("cookie=%v local=%s", cookie, got)
	}

	// Malformed cookie and header: both replaced.
	cookie, got = initRequest(t, "bad", "bad")
	if cookie == nil || ParseID(cookie.Value) == nil || got == "bad" {
		t.Fatalf("cookie=%v local=%s", cookie, got)
	}
}
