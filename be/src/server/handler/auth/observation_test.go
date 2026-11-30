package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"argus_be/src/database/models"
	"argus_be/src/server/handler/browser"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// observe builds an observation for a request carrying the given device cookie.
func observe(t *testing.T, deviceID string, localStorageID any) *models.Observation {
	t.Helper()
	accountID := uuid.New()
	var observation *models.Observation

	app := fiber.New()
	app.Post("/", func(c *fiber.Ctx) error {
		observation = newObservation(c, accountID, "login", localStorageID)
		return nil
	})

	req := httptest.NewRequest("POST", "/", nil)
	if deviceID != "" {
		req.AddCookie(&http.Cookie{Name: browser.DeviceCookieName, Value: deviceID})
	}
	if _, err := app.Test(req); err != nil {
		t.Fatal(err)
	}

	if observation.AccountID != accountID || observation.EventType != "login" {
		t.Fatalf("wrong account or event: %+v", observation)
	}
	return observation
}

func TestNewObservationValidIdentifiers(t *testing.T) {
	deviceID, localID := uuid.NewString(), uuid.NewString()
	o := observe(t, deviceID, localID)
	if o.DeviceCookieID == nil || o.DeviceCookieID.String() != deviceID {
		t.Fatalf("device ID=%v want %s", o.DeviceCookieID, deviceID)
	}
	if o.LocalStorageID == nil || o.LocalStorageID.String() != localID {
		t.Fatalf("local ID=%v want %s", o.LocalStorageID, localID)
	}
}

func TestNewObservationInvalidIdentifiersAreNull(t *testing.T) {
	for _, tc := range []struct {
		device string
		local  any
	}{{"", nil}, {"bad", "bad"}, {uuid.Nil.String(), 42}} {
		if o := observe(t, tc.device, tc.local); o.DeviceCookieID != nil || o.LocalStorageID != nil {
			t.Fatalf("%v: expected NULL identifiers, got %+v", tc, o)
		}
	}
}
