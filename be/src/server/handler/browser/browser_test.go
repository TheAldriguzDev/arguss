package browser

import (
	"bytes"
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
		name  string
		value any
		ok    bool
	}{
		{"valid v4", valid, true},
		{"nil value", nil, false},
		{"empty", "", false},
		{"not a string", 123, false},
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
				t.Fatalf("ParseID(%v) = %v, want ok=%v", tc.value, id, tc.ok)
			}
			if tc.ok && id.String() != tc.value {
				t.Fatalf("identifier changed: %v", id)
			}
		})
	}
}

// initRequest calls /browser/init with an optional device cookie and returns
// the device cookie set by the response (if any) and the local storage ID.
func initRequest(t *testing.T, deviceID, body string) (*http.Cookie, string) {
	t.Helper()
	app := fiber.New()
	app.Post("/browser/init", Init)

	req := httptest.NewRequest("POST", "/browser/init", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if deviceID != "" {
		req.AddCookie(&http.Cookie{Name: DeviceCookieName, Value: deviceID})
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
	localID, _ := data["localStorageId"].(string)
	if ParseID(localID) == nil {
		t.Fatalf("invalid localStorageId: %v", data["localStorageId"])
	}

	cookies := resp.Cookies()
	if len(cookies) > 1 {
		t.Fatalf("unexpected cookies: %v", cookies)
	}
	if len(cookies) == 1 {
		return cookies[0], localID
	}
	return nil, localID
}

func TestInitFirstVisit(t *testing.T) {
	cookie, localID := initRequest(t, "", `{"localStorageId":null}`)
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

func TestInitPreservesValidIdentifiers(t *testing.T) {
	deviceID, localID := uuid.NewString(), uuid.NewString()
	cookie, got := initRequest(t, deviceID, `{"localStorageId":"`+localID+`"}`)
	if cookie != nil {
		t.Fatalf("valid device cookie was replaced: %v", cookie)
	}
	if got != localID {
		t.Fatalf("local storage ID changed: %s != %s", got, localID)
	}
}

func TestInitReplacesOnlyInvalidIdentifiers(t *testing.T) {
	deviceID, localID := uuid.NewString(), uuid.NewString()

	// Cookie deleted: new cookie, local storage ID preserved.
	cookie, got := initRequest(t, "", `{"localStorageId":"`+localID+`"}`)
	if cookie == nil || cookie.Value == localID || got != localID {
		t.Fatalf("cookie=%v local=%s", cookie, got)
	}

	// Local storage cleared: new local ID, cookie preserved.
	cookie, got = initRequest(t, deviceID, `{"localStorageId":null}`)
	if cookie != nil || got == deviceID {
		t.Fatalf("cookie=%v local=%s", cookie, got)
	}

	// Malformed cookie and local ID: both replaced.
	for _, body := range []string{`{"localStorageId":"bad"}`, `{"localStorageId":42}`, `{}`} {
		cookie, got = initRequest(t, "bad", body)
		if cookie == nil || ParseID(cookie.Value) == nil || got == "bad" {
			t.Fatalf("body=%s cookie=%v local=%s", body, cookie, got)
		}
	}
}

func TestInitRejectsInvalidRequests(t *testing.T) {
	app := fiber.New()
	app.Post("/browser/init", Init)
	for contentType, want := range map[string]int{"application/json": 400, "text/plain": 415} {
		req := httptest.NewRequest("POST", "/browser/init", bytes.NewBufferString(`{`))
		req.Header.Set("Content-Type", contentType)
		resp, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want || len(resp.Cookies()) != 0 {
			t.Fatalf("%s: status=%d cookies=%d", contentType, resp.StatusCode, len(resp.Cookies()))
		}
	}
}
