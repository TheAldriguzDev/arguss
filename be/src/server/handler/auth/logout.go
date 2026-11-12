package auth

import (
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
)

func Logout(c *fiber.Ctx) error {
	// Logout the user
	middleware.ClearSessionCookie(c)

	return c.JSON(fiber.Map{"success": true})
}
