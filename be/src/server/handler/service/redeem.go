package service

import (
	"argus_be/src/config"
	"argus_be/src/database"
	accountDAO "argus_be/src/database/DAO/account"
	observationDAO "argus_be/src/database/DAO/observation"
	promotionDAO "argus_be/src/database/DAO/promotion"
	redemptionDAO "argus_be/src/database/DAO/redemption"
	"argus_be/src/database/models"
	"argus_be/src/detection"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/middleware"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RedeemData contains the promotion code submitted by the customer and,
// optionally, the shipping address, used as a correlation signal.
type RedeemData struct {
	Code    string       `json:"code" validate:"required,max=64"`
	Address *AddressData `json:"address"`
}

// AddressData is a shipping address; Country is an ISO 3166-1 alpha-2 code.
type AddressData struct {
	Street     string `json:"street" validate:"required,max=200"`
	Number     string `json:"number" validate:"required,max=20"`
	PostalCode string `json:"postalCode" validate:"required,max=20"`
	City       string `json:"city" validate:"required,max=100"`
	Country    string `json:"country" validate:"required,iso3166_1_alpha2"`
}

// RedeemResponse is the outcome of a redemption. Detection details are
// included only when config.ExposeDetection is set (development honeypage);
// otherwise they are stored for review and never returned.
type RedeemResponse struct {
	RedemptionID uuid.UUID         `json:"redemptionId"`
	Code         string            `json:"code"`
	Status       string            `json:"status"`
	Detection    *DetectionDetails `json:"detection,omitempty"`
}

// DetectionDetails is the assessment shown on the honeypage.
type DetectionDetails struct {
	RiskScore               int                    `json:"riskScore"`
	Reasons                 []detection.Reason     `json:"reasons"`
	PotentialLinkedAccounts []LinkedAccountDetails `json:"potentialLinkedAccounts"`
}

// LinkedAccountDetails adds the email to a linked account, for display.
type LinkedAccountDetails struct {
	detection.LinkedAccount
	Email string `json:"email"`
}

var redeemValidator = validator.New(validator.WithRequiredStructEnabled())

// redeemTimeout bounds the redemption transaction, including the time spent
// waiting for the promotion lock. It matches the server's WriteTimeout.
const redeemTimeout = 10 * time.Second

// errInvalidPromotion rejects unknown and inactive promotion codes alike.
var errInvalidPromotion = fiber.NewError(fiber.StatusNotFound, "Invalid or inactive promotion code")

// Redeem API's handler: evaluates a redemption attempt with the detection
// engine and stores the attempt, its observation and its assessment.
func Redeem(c *fiber.Ctx) error {
	// 1. Parse and validate the promotion code and the shipping address.
	payload, err := parseRedeemData(c)
	if err != nil {
		return err
	}
	code := payload.Code

	// 2. Build the redeem observation from the validated session and browser
	// identifiers stored by EnableJWT and EnableBrowserIdentification.
	observation, err := newRedeemObservation(c, payload.Address)
	if err != nil {
		return err
	}

	// 3. Check, assess and persist atomically. Attempts on the same promotion
	// wait for each other (see redeem), hence the longer timeout. On timeout
	// the transaction is rolled back: nothing is approved.
	ctx, cancel := context.WithTimeout(c.UserContext(), redeemTimeout)
	defer cancel()

	var redemption *models.Redemption
	var details *DetectionDetails
	err = database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var result detection.Result
		redemption, result, err = redeem(tx, code, observation)
		if err != nil || !config.ExposeDetection {
			return err
		}
		details, err = newDetectionDetails(tx, result)
		return err
	})

	// The account in a valid session may have been deleted.
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return fiber.NewError(fiber.StatusUnauthorized, "Account not found")
	}
	if err != nil {
		return fmt.Errorf("redeem promotion: %w", err)
	}

	// 4. Return the outcome (and, in development, the detection details).
	return c.Status(fiber.StatusCreated).JSON(RedeemResponse{
		RedemptionID: redemption.ID,
		Code:         code,
		Status:       redemption.Status,
		Detection:    details,
	})
}

// parseRedeemData returns the validated payload, with the code trimmed.
func parseRedeemData(c *fiber.Ctx) (RedeemData, error) {
	var payload RedeemData
	if !c.Is("json") {
		return payload, fiber.NewError(fiber.StatusUnsupportedMediaType, "Content-Type must be application/json")
	}

	if err := c.BodyParser(&payload); err != nil {
		return payload, fiber.NewError(fiber.StatusBadRequest, "Invalid JSON data")
	}

	payload.Code = strings.TrimSpace(payload.Code)
	if err := redeemValidator.Struct(payload); err != nil {
		return payload, fiber.NewError(fiber.StatusBadRequest, "Invalid payload")
	}

	return payload, nil
}

// newRedeemObservation builds the observation of the current attempt. The
// account and identifiers come from the middleware, never from the body; the
// address is stored both as submitted and normalized.
func newRedeemObservation(c *fiber.Ctx, address *AddressData) (*models.Observation, error) {
	accountID, ok := c.Locals("uuid").(uuid.UUID)
	deviceID, okDevice := c.Locals(middleware.DeviceIDLocal).(*uuid.UUID)
	localID, okLocal := c.Locals(middleware.LocalIDLocal).(*uuid.UUID)

	if !ok || !okDevice || !okLocal || deviceID == nil || localID == nil {
		return nil, errors.New("redeem requires EnableJWT and EnableBrowserIdentification")
	}

	observation := &models.Observation{
		AccountID:      accountID,
		EventType:      "redeem",
		DeviceCookieID: deviceID,
		LocalStorageID: localID,
	}
	browser.AddSignals(c, observation)

	if address != nil {
		original := models.Address(*address)
		normalized := detection.NormalizeAddress(original)
		observation.Address, observation.NormalizedAddress = &original, &normalized
	}

	return observation, nil
}

// redeem runs the redemption workflow inside the transaction tx and returns
// the stored redemption with its assessment.
// Locking the promotion row serializes concurrent attempts on the same
// promotion, so every check below sees the previously committed redemptions.
func redeem(tx *gorm.DB, code string, observation *models.Observation) (*models.Redemption, detection.Result, error) {
	// Retrieve and lock the promotion (SELECT ... FOR UPDATE).
	promotion, err := promotionDAO.GetPromotionByCode(tx.Clauses(clause.Locking{Strength: "UPDATE"}), code)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, detection.Result{}, errInvalidPromotion
	}
	if err != nil {
		return nil, detection.Result{}, err
	}
	if promotion.Active == nil || !*promotion.Active {
		return nil, detection.Result{}, errInvalidPromotion
	}

	// Assess the attempt with the detection engine.
	result, err := assess(tx, promotion.ID, observation)
	if err != nil {
		return nil, detection.Result{}, err
	}

	// Persist the observation and the redemption with its assessment.
	if err := observationDAO.CreateObservation(tx, observation); err != nil {
		return nil, detection.Result{}, err
	}

	redemption, err := newRedemption(promotion.ID, observation, result)
	if err != nil {
		return nil, detection.Result{}, err
	}

	return redemption, result, redemptionDAO.CreateRedemption(tx, redemption)
}

// assess retrieves the historical data needed by the detection engine and
// runs account correlation followed by the risk assessment.
func assess(tx *gorm.DB, promotionID uuid.UUID, observation *models.Observation) (detection.Result, error) {
	history, err := observationDAO.GetMatchingObservations(tx, *observation)
	if err != nil {
		return detection.Result{}, err
	}
	linked := detection.FindLinkedAccounts(*observation, history)

	alreadyRedeemed, err := redemptionDAO.HasApprovedRedemption(tx, observation.AccountID, promotionID)
	if err != nil {
		return detection.Result{}, err
	}

	redemptions, err := redemptionDAO.GetApprovedRedemptionsByAccounts(tx, detection.LinkedAccountIDs(linked), promotionID)
	if err != nil {
		return detection.Result{}, err
	}

	return detection.AssessRedemption(detection.RedemptionAttempt{
		PromotionID:       promotionID,
		AlreadyRedeemed:   alreadyRedeemed,
		LinkedAccounts:    linked,
		LinkedRedemptions: redemptions,
	}), nil
}

// newRedemption converts the detection result into the Redemption model,
// serializing reasons and linked accounts into their JSONB columns.
func newRedemption(promotionID uuid.UUID, observation *models.Observation, result detection.Result) (*models.Redemption, error) {
	reasons, err := json.Marshal(result.Reasons)
	if err != nil {
		return nil, err
	}

	linked, err := json.Marshal(result.PotentialLinkedAccounts)
	if err != nil {
		return nil, err
	}

	return &models.Redemption{
		AccountID:               observation.AccountID,
		PromotionID:             promotionID,
		ObservationID:           observation.ID,
		RiskScore:               result.RiskScore,
		Reasons:                 reasons,
		PotentialLinkedAccounts: linked,
		Status:                  result.Status,
	}, nil
}

// newDetectionDetails adds the linked accounts' emails to the assessment,
// so the honeypage can show who the current account is linked to.
func newDetectionDetails(tx *gorm.DB, result detection.Result) (*DetectionDetails, error) {
	accounts, err := accountDAO.GetAccountsByIDs(tx, detection.LinkedAccountIDs(result.PotentialLinkedAccounts))
	if err != nil {
		return nil, err
	}

	emails := map[uuid.UUID]string{}
	for _, account := range accounts {
		emails[account.ID] = account.Email
	}

	linked := make([]LinkedAccountDetails, 0, len(result.PotentialLinkedAccounts))
	for _, account := range result.PotentialLinkedAccounts {
		linked = append(linked, LinkedAccountDetails{LinkedAccount: account, Email: emails[account.AccountID]})
	}

	return &DetectionDetails{
		RiskScore:               result.RiskScore,
		Reasons:                 result.Reasons,
		PotentialLinkedAccounts: linked,
	}, nil
}
