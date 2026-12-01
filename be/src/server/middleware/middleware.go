package middleware

import (
	"context"
	"errors"
	"log"
	"time"

	"argus_be/src/config"
	"argus_be/src/server/handler/browser"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/healthcheck"
	"github.com/gofiber/fiber/v2/middleware/helmet"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// ErrorHandler keeps API errors consistent and hides unexpected failures.
func ErrorHandler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	message := "Internal Server Error"

	var httpError *fiber.Error
	if errors.As(err, &httpError) {
		code = httpError.Code

		// Only expose expected client errors.
		if code < 500 {
			message = httpError.Message
		}
	}

	// Log unexpected server errors.
	if code >= 500 {
		log.Printf("HTTP error: %v", err)
	}

	return c.Status(code).JSON(fiber.Map{
		"error": message,
	})
}

// Setup several default middlewares
func SetupDefaultMiddlewares(app *fiber.App, ping func(context.Context) error) {
	// Recover from panic to avoid going completely offline on error
	app.Use(recover.New())

	app.Use(cors.New(cors.Config{
		AllowOrigins:     config.CORSOrigins,
		AllowHeaders:     "Content-Type, " + browser.LocalIDHeader + ", " + browser.FingerprintHeader,
		AllowCredentials: true,
	}))

	app.Use(helmet.New())

	// Probes remain available when API clients hit the limiter.
	app.Use(healthcheck.New(healthcheck.Config{
		LivenessEndpoint:  "/isLive",
		ReadinessEndpoint: "/isReady",
		ReadinessProbe: func(c *fiber.Ctx) bool {
			ctx, cancel := context.WithTimeout(c.UserContext(), 2*time.Second)
			defer cancel()
			return ping(ctx) == nil
		},
	}))

	app.Use(limiter.New(limiter.Config{
		Max: 300, Expiration: time.Minute,
		LimitReached: func(c *fiber.Ctx) error { return fiber.NewError(fiber.StatusTooManyRequests, "Too many requests") },
	}))
}

func SetSessionCookie(c *fiber.Ctx, token string, expires time.Time) {
	c.Cookie(&fiber.Cookie{Name: "argus-id", Value: token, HTTPOnly: true,
		Secure: config.CookieSecure, SameSite: config.CookieSameSite, Path: "/", Expires: expires})
}

func ClearSessionCookie(c *fiber.Ctx) { SetSessionCookie(c, "", time.Unix(0, 0)) }

// EnableJWT returns a Fiber middleware that checks whether
// the user has a valid JWT authentication cookie.
func EnableJWT() fiber.Handler {
	// This function is executed for every request
	// passing through the middleware.
	return func(c *fiber.Ctx) error {
		// 1. Read the JWT from the "argus-id" cookie.
		tokenString := c.Cookies("argus-id")

		// If the cookie doesn't exist, reject the request.
		if tokenString == "" {
			return fiber.NewError(
				fiber.StatusUnauthorized,
				"Missing argus-id",
			)
		}

		// 2. Parse and validate the JWT.
		token, err := jwt.Parse(
			tokenString,

			// Provide the secret key used to verify
			// the token's HMAC signature.
			func(*jwt.Token) (any, error) {
				return []byte(config.JWTSecret), nil
			},

			// Only accept JWTs signed with HS256.
			jwt.WithValidMethods(
				[]string{jwt.SigningMethodHS256.Alg()},
			),

			// Require the JWT to contain an expiration (exp).
			jwt.WithExpirationRequired(),
		)

		// Reject invalid signatures, expired tokens,
		// malformed tokens, or other validation failures.
		if err != nil || !token.Valid {
			return fiber.NewError(
				fiber.StatusUnauthorized,
				"Invalid or expired argus-id",
			)
		}

		// 3. Extract the claims (JWT payload).
		claims, ok := token.Claims.(jwt.MapClaims)
		if !ok {
			return fiber.NewError(
				fiber.StatusUnauthorized,
				"Invalid JWT claims",
			)
		}

		// 4. Extract the user's ID from the claims.
		userID, ok := claims["userID"].(string)
		if !ok {
			return fiber.NewError(
				fiber.StatusUnauthorized,
				"Invalid userID",
			)
		}

		// Convert the userID string into a UUID.
		// This also validates its format.
		id, err := uuid.Parse(userID)
		if err != nil {
			return fiber.NewError(
				fiber.StatusUnauthorized,
				"Invalid userID",
			)
		}

		// 5. Retrieve the token's expiration timestamp.
		expires, err := claims.GetExpirationTime()
		if err != nil || expires == nil {
			return fiber.NewError(
				fiber.StatusUnauthorized,
				"Invalid expiration",
			)
		}

		now := time.Now()

		// 6. Sliding session:
		// If the JWT expires in less than 30 minutes,
		// generate a new token valid for another 3 hours.
		if expires.Time.Before(now.Add(30 * time.Minute)) {

			newExpiry := now.Add(3 * time.Hour)

			// Update the expiration (exp) and
			// issued-at (iat) timestamps in the payload.
			claims["exp"], claims["iat"] = newExpiry.Unix(), now.Unix()

			// Create a new JWT using the updated claims.
			renewed := jwt.NewWithClaims(
				jwt.SigningMethodHS256,
				claims,
			)

			// Sign the new token with the server's secret.
			signed, err := renewed.SignedString(
				[]byte(config.JWTSecret),
			)
			if err != nil {
				return errors.New("could not renew session")
			}

			// Send the renewed JWT to the browser
			// by updating the authentication cookie.
			SetSessionCookie(c, signed, newExpiry)
		}

		// 7. Store validated information in Fiber's
		// request-local context for subsequent handlers.
		c.Locals("user", token)
		c.Locals("uuid", id)
		c.Locals("claims", claims)

		// 8. Authentication succeeded.
		// Continue to the next middleware or endpoint.
		return c.Next()
	}
}
