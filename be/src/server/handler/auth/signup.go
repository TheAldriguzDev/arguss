package auth

import (
	"argus_be/src/database"
	accountDAO "argus_be/src/database/DAO/account"
	emailDAO "argus_be/src/database/DAO/email"
	observationDAO "argus_be/src/database/DAO/observation"
	"argus_be/src/database/models"
	"argus_be/src/signals/email"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

/*
	TODO: Create endpoint for signup with the following fields:
		- Name
		- Surname
		- Optional MiddleName
		- Email
		- Password

	The response should be the same as Login, when a Login is successful
	Needs to integrate the API calls to supabse before returning the response
*/

// SignupData contains the data received during registration.
type SignupData struct {
	FirstName   string `json:"firstName" validate:"required,max=100"`
	MiddleNames string `json:"middleNames" validate:"omitempty,max=100"`
	LastName    string `json:"lastName" validate:"required,max=100"`
	Email       string `json:"email" validate:"required,email,max=254"`
	PhoneNumber string `json:"phoneNumber" validate:"omitempty,e164"`
	Password    string `json:"password" validate:"required,min=8"`
}

var signupValidator = validator.New(validator.WithRequiredStructEnabled())

// sanitize normalizes the submitted data before validation.
func (s *SignupData) sanitize() {
	s.FirstName = strings.TrimSpace(s.FirstName)
	s.MiddleNames = strings.TrimSpace(s.MiddleNames)
	s.LastName = strings.TrimSpace(s.LastName)

	s.Email = strings.ToLower(strings.TrimSpace(s.Email))
	s.PhoneNumber = strings.TrimSpace(s.PhoneNumber)

	// Never trim or otherwise modify the password.
}

// validate checks the fields using go-playground/validator.
func (s *SignupData) validate() error {
	if err := signupValidator.Struct(s); err != nil {
		return err
	}

	// bcrypt only supports passwords up to 72 bytes.
	if len([]byte(s.Password)) > 72 {
		return errors.New("password exceeds 72 bytes")
	}

	return nil
}

// Signup API's handler
func Signup(c *fiber.Ctx) error {
	var payload SignupData

	// 1. Parse the incoming JSON.
	if err := c.BodyParser(&payload); err != nil {
		return fiber.NewError(
			fiber.StatusBadRequest,
			"Invalid JSON data",
		)
	}

	// 2. Sanitize and validate the user input.
	payload.sanitize()

	if err := payload.validate(); err != nil {
		if _, ok := err.(validator.ValidationErrors); ok {
			return fiber.NewError(fiber.StatusBadRequest, "Invalid payload")
		}

		return fmt.Errorf("an error occured while validating the payload")
	}

	// 3. Extract the email features used for correlation. The address used
	// for authentication is never modified, and neither a disposable domain
	// nor a canonical email shared with other accounts rejects the signup.
	features, err := email.Extract(payload.Email)
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "Invalid payload")
	}

	// 4. Hash the password before storing it.
	passwordHash, err := bcrypt.GenerateFromPassword(
		[]byte(payload.Password),
		bcrypt.DefaultCost,
	)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	// 5. Convert the optional phone number into a nullable field.
	var phoneNumber *string

	if payload.PhoneNumber != "" {
		phoneNumber = &payload.PhoneNumber
	}

	// 6. Prepare the account model.
	// Role and Status are assigned by the server, never by the client.
	account := models.Account{
		FirstName:    payload.FirstName,
		MiddleNames:  payload.MiddleNames,
		LastName:     payload.LastName,
		Email:        payload.Email,
		PhoneNumber:  phoneNumber,
		PasswordHash: string(passwordHash),
		Role:         "customer",
		Status:       "active",
	}

	// 7. Save the account, its email features and its signup observation to
	// Supabase using GORM, in a single transaction.
	ctx, cancel := context.WithTimeout(
		c.UserContext(),
		5*time.Second,
	)
	defer cancel()

	observation := newObservation(c, uuid.Nil, "signup")
	err = database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return persistSignup(tx, &account, features, observation)
	})

	if err != nil {
		return fmt.Errorf("An error occured while creating the account: %w", err)
	}

	// 8. Generate the JWT, set the cookie and return the account.
	return createSession(c, &account, fiber.StatusCreated)
}

// persistSignup creates the account, then its email features and its signup
// observation, both assigned to the new account ID. Run inside a transaction,
// a failure of any write rolls back the whole signup: no account exists
// without its email features and browser identifiers.
func persistSignup(tx *gorm.DB, account *models.Account, features email.Features, observation *models.Observation) error {
	if err := accountDAO.CreateAccount(tx, account); err != nil {
		return err
	}

	if err := emailDAO.CreateEmailFeatures(tx, emailDAO.FromFeatures(account.ID, features)); err != nil {
		return err
	}

	observation.AccountID = account.ID
	return observationDAO.CreateObservation(tx, observation)
}
