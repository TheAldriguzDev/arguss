package browser

import (
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// InitData contains the local storage identifier currently held by the browser.
// It is typed as any so that a malformed value (e.g. a number) is treated as an
// invalid identifier and replaced, instead of rejecting the whole request.
type InitData struct {
	LocalStorageID any `json:"localStorageId"`
}

// InitResponse returns the local storage identifier the browser must keep.
// The device identifier is never returned: it lives only in the HttpOnly cookie.
type InitResponse struct {
	LocalStorageID uuid.UUID `json:"localStorageId"`
}

// Init validates both browser identifiers independently and issues new ones
// for those that are missing or invalid. A deleted identifier is never restored
// from the other one: each signal must reflect what the browser actually kept.
func Init(c *fiber.Ctx) error {
	if !c.Is("json") {
		return fiber.NewError(
			fiber.StatusUnsupportedMediaType,
			"Content-Type must be application/json",
		)
	}

	var payload InitData

	if err := c.BodyParser(&payload); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "Invalid JSON data")
	}

	// Cookie identifier: keep it if valid, otherwise issue a new one.
	if DeviceID(c) == nil {
		setDeviceCookie(c, uuid.New())
	}

	return c.JSON(InitResponse{LocalStorageID: ensureID(payload.LocalStorageID)})
}

// ensureID returns the given identifier if valid, or a new random UUID v4.
func ensureID(value any) uuid.UUID {
	if id := ParseID(value); id != nil {
		return *id
	}

	return uuid.New()
}
