package auth

import (
	"argus_be/src/config"
	"argus_be/src/database/models"
	"argus_be/src/server/middleware"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Account is part of the response used during Signup or Login flows
type Account struct {
	ID          uuid.UUID `json:"id"`
	FirstName   string    `json:"firstName"`
	MiddleNames string    `json:"middleNames"`
	LastName    string    `json:"lastName"`
	Email       string    `json:"email"`
	PhoneNumber *string   `json:"phoneNumber"`
	Role        string    `json:"role"`
}

// AuthResponse is the response used by both Signup and Login
type AuthResponse struct {
	Type string  `json:"type"`
	Path string  `json:"path"`
	User Account `json:"user"`
}

// Generates a JWT, sets the authentication cookie,
// and returns the account information.
func createSession(c *fiber.Ctx, account *models.Account, status int) error {
	now := time.Now()
	expiry := now.Add(3 * time.Hour)

	// These claims match the existing EnableJWT middleware.
	claims := jwt.MapClaims{
		"userID":      account.ID.String(),
		"accountType": account.Role,
		"iat":         now.Unix(),
		"exp":         expiry.Unix(),
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)

	signedToken, err := token.SignedString([]byte(config.JWTSecret))
	if err != nil {
		return fmt.Errorf("sign JWT: %w", err)
	}

	// Store the token in the authentication cookie.
	middleware.SetSessionCookie(c, signedToken, expiry)

	path := "/redeem"
	if account.Role == "admin" {
		path = "/admin"
	}

	return c.Status(status).JSON(AuthResponse{
		Type: account.Role,
		Path: path,
		User: Account{
			ID:          account.ID,
			FirstName:   account.FirstName,
			MiddleNames: account.MiddleNames,
			LastName:    account.LastName,
			Email:       account.Email,
			PhoneNumber: account.PhoneNumber,
			Role:        account.Role,
		},
	})
}
