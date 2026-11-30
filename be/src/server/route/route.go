package route

import (
	"argus_be/src/server/handler/auth"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
)

func SetUpRoutes(app *fiber.App) {
	// /auth is not "protected" (login)
	createAuthRoutes(app.Group("/auth"))

	// /browser is public: identifiers are issued before authentication
	createBrowserRoutes(app.Group("/browser"))

	// /api can be used only by logged users
	api := app.Group("/api", middleware.EnableJWT())
	createServiceRoutes(api)
}

func createAuthRoutes(router fiber.Router) {
	// Login
	router.Post("/login", auth.Login)

	// Logout the user
	router.Post("/logout", auth.Logout)

	// Signup the user
	router.Post("/signup", auth.Signup)
}

func createBrowserRoutes(router fiber.Router) {
	// Validate or issue the persistent browser identifiers
	router.Post("/init", browser.Init)
}

func createServiceRoutes(router fiber.Router) {
	router.Post("/redeem", func(c *fiber.Ctx) error {
		return fiber.NewError(fiber.StatusNotImplemented, "Redemption is not implemented yet")
	})
}
