package main

import (
	"log"
	"time"

	"argus_be/src/config"
	"argus_be/src/database"
	"argus_be/src/logger"
	"argus_be/src/server/middleware"
	"argus_be/src/server/route"

	"github.com/gofiber/fiber/v2"
)

func main() {
	// Create the logger
	logger.New(logger.WithPrefix("SERVER"), logger.WithTimestamp("2006-01-02 15:04:05"))

	// Load configuration.
	if err := config.LoadConfig(); err != nil {
		logger.LOGGER.Error(err.Error())
		return
	}

	// Initialize the database.
	if err := database.Connect(); err != nil {
		logger.LOGGER.Error(err.Error())
		return
	}
	defer database.Close()

	// Create the new fiber application
	app := fiber.New(fiber.Config{
		AppName:      "Argus Backend Server",
		ErrorHandler: middleware.ErrorHandler,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  30 * time.Second,
	})

	// Register the middlewares
	middleware.SetupDefaultMiddlewares(app, database.Ping)
	// Setup the routes
	route.SetUpRoutes(app)

	// Set up the middleware that detects if the requested endpoint does not exists
	app.Use(func(c *fiber.Ctx) error {
		// Create a JSON response
		response := fiber.Map{
			"error": "Not found",
		}

		// Send the JSON response
		return c.Status(404).JSON(response)
	})

	if err := app.Listen(":3000"); err != nil {
		log.Fatal(err)
	}
}
