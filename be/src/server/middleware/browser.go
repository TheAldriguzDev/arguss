package middleware

import (
	"argus_be/src/server/handler/browser"

	"github.com/gofiber/fiber/v2"
)

// Keys of the validated browser identifiers stored in c.Locals().
const (
	DeviceIDLocal = "deviceID"
	LocalIDLocal  = "localID"
)

// EnableBrowserIdentification returns a Fiber middleware that requires both
// browser identifiers to be present and valid. It never generates identifiers:
// that is the responsibility of /browser/init.
//
// The identifiers are correlation signals, not credentials: this checks their
// presence and format, not that they were issued by Argus.
func EnableBrowserIdentification() fiber.Handler {
	return func(c *fiber.Ctx) error {
		// 1. Validate the cookie and the header identifiers.
		deviceID := browser.DeviceID(c)
		localID := browser.LocalID(c)

		// 2. Reject the request unless both identifiers are valid.
		if deviceID == nil && localID == nil {
			return fiber.NewError(
				fiber.StatusBadRequest,
				"Missing or invalid browser identifiers",
			)
		}

		if deviceID == nil {
			return fiber.NewError(
				fiber.StatusBadRequest,
				"Missing or invalid "+browser.DeviceCookieName+" cookie",
			)
		}

		if localID == nil {
			return fiber.NewError(
				fiber.StatusBadRequest,
				"Missing or invalid "+browser.LocalIDHeader+" header",
			)
		}

		// 3. Store the validated identifiers for subsequent handlers.
		c.Locals(DeviceIDLocal, deviceID)
		c.Locals(LocalIDLocal, localID)

		return c.Next()
	}
}
