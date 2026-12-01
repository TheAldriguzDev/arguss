package auth

import (
	"argus_be/src/database/models"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// newObservation records the browser identifiers and signals seen during a
// successful signup or login. The account ID always comes from the backend;
// the identifiers were already validated by EnableBrowserIdentification.
func newObservation(c *fiber.Ctx, accountID uuid.UUID, eventType string) *models.Observation {
	// A missing local (route without the middleware) is stored as NULL.
	deviceID, _ := c.Locals(middleware.DeviceIDLocal).(*uuid.UUID) // From Cookie
	localID, _ := c.Locals(middleware.LocalIDLocal).(*uuid.UUID)   // From Local storage

	observation := &models.Observation{
		AccountID:      accountID,
		EventType:      eventType,
		DeviceCookieID: deviceID,
		LocalStorageID: localID,
	}
	browser.AddSignals(c, observation)

	return observation
}
