package route

import (
	"argus_be/src/server/handler/auth"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/handler/service"
	"argus_be/src/server/middleware"

	"github.com/gofiber/fiber/v2"
)

func SetUpRoutes(app *fiber.App) {
	// /auth is not "protected" (login)
	createAuthRoutes(app.Group("/auth"))

	// /browser is public: identifiers are issued before authentication
	createBrowserRoutes(app.Group("/browser"))

	// /api can be used only by logged users with valid browser identifiers
	api := app.Group("/api", middleware.EnableJWT(), middleware.EnableBrowserIdentification())
	createServiceRoutes(api)
}

func createAuthRoutes(router fiber.Router) {
	// Signup and login require valid browser identifiers
	browserID := middleware.EnableBrowserIdentification()

	// Login
	router.Post("/login", browserID, auth.Login)

	// Logout the user (always accessible, even without browser identifiers)
	router.Post("/logout", auth.Logout)

	// Signup the user
	router.Post("/signup", browserID, auth.Signup)
}

func createBrowserRoutes(router fiber.Router) {
	// Validate or issue the persistent browser identifiers
	router.Post("/init", browser.Init)
}

func createServiceRoutes(router fiber.Router) {
	// List the promotions that can currently be redeemed
	router.Get("/promotions", service.GetActivePromotions)

	router.Post("/redeem", func(c *fiber.Ctx) error {
		return fiber.NewError(fiber.StatusNotImplemented, "Redemption is not implemented yet")
	})
}
