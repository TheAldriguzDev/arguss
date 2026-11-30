package browser

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// InitResponse returns the local storage identifier the browser must keep.
// The device identifier is never returned: it lives only in the HttpOnly cookie.
type InitResponse struct {
	LocalStorageID uuid.UUID `json:"localStorageId"`
}

// Init validates both browser identifiers independently and issues new ones
// for those that are missing or invalid. A deleted identifier is never restored
// from the other one: each signal must reflect what the browser actually kept.
// No request body is needed: the identifiers arrive via cookie and header.
func Init(c *fiber.Ctx) error {
	// Cookie identifier: keep it if valid, otherwise issue a new one.
	if DeviceID(c) == nil {
		setDeviceCookie(c, uuid.New())
	}

	return c.JSON(InitResponse{LocalStorageID: ensureLocalID(c)})
}

// ensureLocalID returns the valid local storage identifier, or a new UUID v4.
func ensureLocalID(c *fiber.Ctx) uuid.UUID {
	if id := LocalID(c); id != nil {
		return *id
	}

	return uuid.New()
}
