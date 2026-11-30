package browser

import (
	"time"

	"argus_be/src/config"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// DeviceCookieName is the cookie holding the persistent browser identifier.
// It is independent of the authentication cookie (argus-id) and survives logout.
const DeviceCookieName = "argus-device-id"

// LocalIDHeader carries the local storage identifier, keeping browser signals
// independent of application-specific JSON payloads.
const LocalIDHeader = "X-Argus-Local-ID"

const deviceCookieLifetime = 365 * 24 * time.Hour

// ParseID returns the identifier only if s is a canonical, lowercase UUID v4,
// which is the only format issued by Argus. Anything else returns nil.
// A valid ID is still untrusted: the client may have forged it, so it is a
// correlation signal, never a credential.
func ParseID(s string) *uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil || id.Version() != 4 || id.Variant() != uuid.RFC4122 || id.String() != s {
		return nil
	}

	return &id
}

// DeviceID returns the valid device identifier sent by the browser, or nil.
func DeviceID(c *fiber.Ctx) *uuid.UUID {
	return ParseID(c.Cookies(DeviceCookieName))
}

// LocalID returns the valid local storage identifier sent by the browser, or nil.
func LocalID(c *fiber.Ctx) *uuid.UUID {
	return ParseID(c.Get(LocalIDHeader))
}

// setDeviceCookie stores a persistent, host-only (no Domain) device cookie.
func setDeviceCookie(c *fiber.Ctx, id uuid.UUID) {
	c.Cookie(&fiber.Cookie{
		Name:     DeviceCookieName,
		Value:    id.String(),
		HTTPOnly: true,
		Secure:   config.CookieSecure,
		SameSite: fiber.CookieSameSiteLaxMode,
		Path:     "/",
		Expires:  time.Now().Add(deviceCookieLifetime),
	})
}
