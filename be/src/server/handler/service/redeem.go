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
	"argus_be/src/server/middleware"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RedeemData contains the promotion code submitted by the customer.
type RedeemData struct {
	Code string `json:"code" validate:"required,max=64"`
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
	Exploration             ExplorationDetails     `json:"exploration"`
}

// ExplorationDetails is the cost and completeness of the graph exploration.
type ExplorationDetails struct {
	detection.Exploration
	ElapsedMs float64 `json:"elapsedMs"`
}

// assessment is the detection result of an attempt with the cost of its
// graph exploration.
type assessment struct {
	result      detection.Result
	exploration ExplorationDetails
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
	// 1. Parse and validate the promotion code.
	code, err := parseRedeemData(c)
	if err != nil {
		return err
	}

	// 2. Build the redeem observation from the validated session and browser
	// identifiers stored by EnableJWT and EnableBrowserIdentification.
	observation, err := newRedeemObservation(c)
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
		var outcome assessment
		redemption, outcome, err = redeem(tx, code, observation)
		if err != nil || !config.ExposeDetection {
			return err
		}
		details, err = newDetectionDetails(tx, outcome)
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

// parseRedeemData returns the trimmed, validated promotion code.
func parseRedeemData(c *fiber.Ctx) (string, error) {
	if !c.Is("json") {
		return "", fiber.NewError(fiber.StatusUnsupportedMediaType, "Content-Type must be application/json")
	}

	var payload RedeemData
	if err := c.BodyParser(&payload); err != nil {
		return "", fiber.NewError(fiber.StatusBadRequest, "Invalid JSON data")
	}

	payload.Code = strings.TrimSpace(payload.Code)
	if err := redeemValidator.Struct(payload); err != nil {
		return "", fiber.NewError(fiber.StatusBadRequest, "Invalid payload")
	}

	return payload.Code, nil
}

// newRedeemObservation builds the observation of the current attempt. The
// account and identifiers come from the middleware, never from the body.
func newRedeemObservation(c *fiber.Ctx) (*models.Observation, error) {
	accountID, ok := c.Locals("uuid").(uuid.UUID)
	deviceID, okDevice := c.Locals(middleware.DeviceIDLocal).(*uuid.UUID)
	localID, okLocal := c.Locals(middleware.LocalIDLocal).(*uuid.UUID)

	if !ok || !okDevice || !okLocal || deviceID == nil || localID == nil {
		return nil, errors.New("redeem requires EnableJWT and EnableBrowserIdentification")
	}

	return &models.Observation{
		AccountID:      accountID,
		EventType:      "redeem",
		DeviceCookieID: deviceID,
		LocalStorageID: localID,
	}, nil
}

// redeem runs the redemption workflow inside the transaction tx and returns
// the stored redemption with its assessment.
// Locking the promotion row serializes concurrent attempts on the same
// promotion, so every check below sees the previously committed redemptions.
func redeem(tx *gorm.DB, code string, observation *models.Observation) (*models.Redemption, assessment, error) {
	// Retrieve and lock the promotion (SELECT ... FOR UPDATE).
	promotion, err := promotionDAO.GetPromotionByCode(tx.Clauses(clause.Locking{Strength: "UPDATE"}), code)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, assessment{}, errInvalidPromotion
	}
	if err != nil {
		return nil, assessment{}, err
	}
	if promotion.Active == nil || !*promotion.Active {
		return nil, assessment{}, errInvalidPromotion
	}

	// Assess the attempt with the detection engine.
	outcome, err := assess(tx, promotion.ID, observation)
	if err != nil {
		return nil, assessment{}, err
	}

	// Persist the observation and the redemption with its assessment.
	if err := observationDAO.CreateObservation(tx, observation); err != nil {
		return nil, assessment{}, err
	}

	redemption, err := newRedemption(promotion.ID, observation, outcome.result)
	if err != nil {
		return nil, assessment{}, err
	}

	return redemption, outcome, redemptionDAO.CreateRedemption(tx, redemption)
}

// assess retrieves the historical data needed by the detection engine and
// runs account correlation (direct, then through the account graph)
// followed by the risk assessment.
func assess(tx *gorm.DB, promotionID uuid.UUID, observation *models.Observation) (assessment, error) {
	history, err := observationDAO.GetMatchingObservations(tx, *observation.DeviceCookieID, *observation.LocalStorageID)
	if err != nil {
		return assessment{}, err
	}

	start := time.Now()
	linked, exploration, err := detection.ExploreLinkedAccounts(*observation, history, graphLookup(tx))
	if err != nil {
		return assessment{}, err
	}
	details := ExplorationDetails{exploration, float64(time.Since(start).Microseconds()) / 1000}
	logExploration(observation.AccountID, details)

	alreadyRedeemed, err := redemptionDAO.HasApprovedRedemption(tx, observation.AccountID, promotionID)
	if err != nil {
		return assessment{}, err
	}

	redemptions, err := redemptionDAO.GetApprovedRedemptionsByAccounts(tx, detection.LinkedAccountIDs(linked), promotionID)
	if err != nil {
		return assessment{}, err
	}

	result := detection.AssessRedemption(detection.RedemptionAttempt{
		PromotionID:       promotionID,
		AlreadyRedeemed:   alreadyRedeemed,
		LinkedAccounts:    linked,
		LinkedRedemptions: redemptions,
	})
	return assessment{result, details}, nil
}

// graphLookup lets the detection engine expand the account graph through
// the observation DAO, inside the redemption transaction.
func graphLookup(tx *gorm.DB) detection.GraphLookup {
	return detection.GraphLookup{
		ObservationsByAccounts: func(accountIDs []uuid.UUID) ([]models.Observation, error) {
			return observationDAO.GetObservationsByAccountIDs(tx, accountIDs)
		},
		ObservationsByIdentifiers: func(deviceCookieIDs, localStorageIDs []uuid.UUID) ([]models.Observation, error) {
			return observationDAO.GetObservationsByIdentifiers(tx, deviceCookieIDs, localStorageIDs)
		},
	}
}

// logExploration records the cost of the graph exploration, and warns when
// a limit truncated it: its linked accounts are then not exhaustive.
func logExploration(accountID uuid.UUID, e ExplorationDetails) {
	if e.Truncated {
		log.Printf("WARNING graph exploration truncated by %s (account %s): linked accounts are not exhaustive; queries=%d identifiers=%d elapsed=%.1fms",
			e.TruncatedBy, accountID, e.Queries, e.IdentifierLookups, e.ElapsedMs)
		return
	}
	log.Printf("graph exploration (account %s): queries=%d identifiers=%d elapsed=%.1fms",
		accountID, e.Queries, e.IdentifierLookups, e.ElapsedMs)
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
func newDetectionDetails(tx *gorm.DB, outcome assessment) (*DetectionDetails, error) {
	result := outcome.result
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
		Exploration:             outcome.exploration,
	}, nil
}
