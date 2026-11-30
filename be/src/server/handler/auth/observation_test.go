package auth

import (
	"net/http/httptest"
	"testing"

	"argus_be/src/database/models"
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// observe builds an observation for a request whose locals were set by
// EnableBrowserIdentification (or left empty when setLocals is false).
func observe(t *testing.T, deviceID, localID *uuid.UUID, setLocals bool) *models.Observation {
	t.Helper()
	accountID := uuid.New()
	var observation *models.Observation

	app := fiber.New()
	app.Get("/", func(c *fiber.Ctx) error {
		if setLocals {
			c.Locals(middleware.DeviceIDLocal, deviceID)
			c.Locals(middleware.LocalIDLocal, localID)
		}
		observation = newObservation(c, accountID, "login")
		return nil
	})
	if _, err := app.Test(httptest.NewRequest("GET", "/", nil)); err != nil {
		t.Fatal(err)
	}

	if observation.AccountID != accountID || observation.EventType != "login" {
		t.Fatalf("wrong account or event: %+v", observation)
	}
	return observation
}

func TestNewObservationUsesLocals(t *testing.T) {
	deviceID, localID := uuid.New(), uuid.New()
	o := observe(t, &deviceID, &localID, true)
	if o.DeviceCookieID == nil || *o.DeviceCookieID != deviceID {
		t.Fatalf("device ID=%v want %s", o.DeviceCookieID, deviceID)
	}
	if o.LocalStorageID == nil || *o.LocalStorageID != localID {
		t.Fatalf("local ID=%v want %s", o.LocalStorageID, localID)
	}
}

func TestNewObservationWithoutLocalsIsNull(t *testing.T) {
	if o := observe(t, nil, nil, false); o.DeviceCookieID != nil || o.LocalStorageID != nil {
		t.Fatalf("expected NULL identifiers, got %+v", o)
	}
}
