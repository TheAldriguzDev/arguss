package auth

import (
	"argus_be/src/database"
	accountDAO "argus_be/src/database/DAO/account"
	observationDAO "argus_be/src/database/DAO/observation"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/bcrypt"
)

type LoginData struct {
	Email    string `json:"email" validate:"required,email"`
	Password string `json:"password" validate:"required"`

	// Browser signal, validated separately: an invalid value never fails the login.
	LocalStorageID any `json:"localStorageId"`
}

var loginValidator = validator.New(validator.WithRequiredStructEnabled())

// sanitize normalizes the email before validation and lookup.
func (payload *LoginData) sanitize() {
	payload.Email = strings.ToLower(strings.TrimSpace(payload.Email))

	// Never modify the password.
}

// validate checks the request fields.
func (payload *LoginData) validate() error {
	return loginValidator.Struct(payload)
}

// Login authenticates the user and starts a session.
func Login(c *fiber.Ctx) error {
	// 1. Ensure the request contains JSON.
	if !c.Is("json") {
		return fiber.NewError(
			fiber.StatusUnsupportedMediaType,
			"Content-Type must be application/json",
		)
	}

	// 2. Parse the request body.
	var payload LoginData

	if err := c.BodyParser(&payload); err != nil {
		return fiber.NewError(
			fiber.StatusBadRequest,
			"Invalid JSON data",
		)
	}

	// 3. Sanitize and validate the credentials.
	payload.sanitize()

	if err := payload.validate(); err != nil {
		if _, ok := err.(validator.ValidationErrors); ok {
			return fiber.NewError(fiber.StatusBadRequest, "Invalid payload")
		}

		return fmt.Errorf("an error occured while validating the payload")
	}

	// 4. Retrieve the account from PostgreSQL.
	ctx, cancel := context.WithTimeout(c.UserContext(), 5*time.Second)
	defer cancel()

	account, err := accountDAO.GetAccountByEmail(
		database.DB.WithContext(ctx),
		payload.Email,
	)

	if err != nil {
		return fiber.NewError(
			fiber.StatusUnauthorized,
			"Invalid email or password",
		)
	}

	// 5. Compare the submitted password with the stored bcrypt hash.
	err = bcrypt.CompareHashAndPassword(
		[]byte(account.PasswordHash),
		[]byte(payload.Password),
	)

	if err != nil {
		return fiber.NewError(
			fiber.StatusUnauthorized,
			"Invalid email or password",
		)
	}

	// 6. Suspended accounts cannot log in.
	if account.Status != "active" {
		return fiber.NewError(
			fiber.StatusForbidden,
			"Your account has been blocked",
		)
	}

	// 7. Record the browser identifiers. On failure no session is created,
	// so every successful login is guaranteed to have an observation.
	err = observationDAO.CreateObservation(
		database.DB.WithContext(ctx),
		newObservation(c, account.ID, "login", payload.LocalStorageID),
	)
	if err != nil {
		return fmt.Errorf("record login observation: %w", err)
	}

	// 8. Create the JWT session and return the account information.
	return createSession(c, account, fiber.StatusOK)
}
