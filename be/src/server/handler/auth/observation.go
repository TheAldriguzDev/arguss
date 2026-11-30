package auth

import (
	"argus_be/src/database/models"
	"argus_be/src/server/handler/browser"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// newObservation records the browser identifiers seen during a successful
// signup or login. The account ID always comes from the backend; missing or
// invalid identifiers are stored as NULL.
func newObservation(c *fiber.Ctx, accountID uuid.UUID, eventType string, localStorageID any) *models.Observation {
	return &models.Observation{
		AccountID:      accountID,
		EventType:      eventType,
		DeviceCookieID: browser.DeviceID(c),
		LocalStorageID: browser.ParseID(localStorageID),
	}
}
