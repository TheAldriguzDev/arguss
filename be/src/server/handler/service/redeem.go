package service

import (
	"argus_be/src/config"
	"argus_be/src/database"
	accountDAO "argus_be/src/database/DAO/account"
	emailDAO "argus_be/src/database/DAO/email"
	observationDAO "argus_be/src/database/DAO/observation"
	promotionDAO "argus_be/src/database/DAO/promotion"
	redemptionDAO "argus_be/src/database/DAO/redemption"
	"argus_be/src/database/models"
	"argus_be/src/detection"
	"argus_be/src/server/handler/browser"
	"argus_be/src/server/middleware"
	"argus_be/src/signals/email"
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

// DetectionDetails is the assessment shown on the honeypage. Scoring
// explains the risk score (base risk, multiplicity bonus, policy version).
type DetectionDetails struct {
	RiskScore               int                    `json:"riskScore"`
	Scoring                 detection.RiskScoring  `json:"scoring"`
	Reasons                 []detection.Reason     `json:"reasons"`
	PotentialLinkedAccounts []LinkedAccountDetails `json:"potentialLinkedAccounts"`
	Exploration             ExplorationDetails     `json:"exploration"`
	Observations            ObservationRetrieval   `json:"observations"`
	Email                   EmailDetails           `json:"email"`
}

// ObservationRetrieval is the outcome of the direct candidate retrieval
// (observations sharing a signal with the current one). Truncated lists the
// tiers whose row limit was reached: their older matches were not compared,
// so the direct links are not exhaustive.
type ObservationRetrieval struct {
	Rows      int                        `json:"rows"`
	Truncated []string                   `json:"truncated"`
	Limits    observationDAO.MatchLimits `json:"limits"`
}

// matchLimits are the row limits of the direct candidate retrieval.
var matchLimits = observationDAO.MatchLimits{
	Identifiers: detection.MaxIdentifierObservations,
	Fingerprint: detection.MaxFingerprintObservations,
	Address:     detection.MaxAddressObservations,
}

// ExplorationDetails is the cost and completeness of the graph exploration.
type ExplorationDetails struct {
	detection.Exploration
	ElapsedMs float64 `json:"elapsedMs"`
}

// EmailDetails describes the current account's email (including the
// account-level disposable flag) and the email candidate retrieval.
// Features is nil when the account has no stored email features.
type EmailDetails struct {
	Features  *email.Features `json:"features"`
	Retrieval EmailRetrieval  `json:"retrieval"`
}

// EmailRetrieval is the outcome and cost of the email candidate retrieval.
// Candidates were compared; only Linked of them reached the correlation
// threshold. Truncated means weaker candidates beyond the limit were skipped.
type EmailRetrieval struct {
	FeaturesMissing bool    `json:"featuresMissing"`
	Candidates      int     `json:"candidates"`
	Linked          int     `json:"linked"`
	Truncated       bool    `json:"truncated"`
	Limit           int     `json:"limit"`
	ElapsedMs       float64 `json:"elapsedMs"`
}

// assessment is the detection result of an attempt with the cost of its
// graph exploration and email retrieval.
type assessment struct {
	result       detection.Result
	exploration  ExplorationDetails
	observations ObservationRetrieval
	email        EmailDetails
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
// address is stored both as submitted and normalized. An address with a field
// that is empty once normalized (only spaces or punctuation) is rejected.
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
		if !detection.CompleteAddress(&normalized) {
			return nil, fiber.NewError(fiber.StatusBadRequest, "Invalid payload")
		}
		observation.Address, observation.NormalizedAddress = &original, &normalized
	}

	return observation, nil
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
// runs account correlation (email: candidate retrieval and pairwise
// comparison; then the account graph, whose edges are browser identifiers and
// exact canonical emails), merges both, then runs the risk assessment with the
// linked accounts' previous redemption statuses. Weaker email links are never
// graph edges.
func assess(tx *gorm.DB, promotionID uuid.UUID, observation *models.Observation) (assessment, error) {
	currentEmail, err := currentEmailFeatures(tx, observation.AccountID)
	if err != nil {
		return assessment{}, err
	}

	emailLinked, emailDetails, err := findEmailLinkedAccounts(tx, observation.AccountID, currentEmail)
	if err != nil {
		return assessment{}, err
	}
	logEmailRetrieval(observation.AccountID, emailDetails.Retrieval)

	history, truncated, err := observationDAO.GetMatchingObservations(tx, *observation, matchLimits)
	if err != nil {
		return assessment{}, err
	}
	retrieval := ObservationRetrieval{Rows: len(history), Truncated: truncated, Limits: matchLimits}
	logObservationRetrieval(observation.AccountID, retrieval)

	seed := detection.EmailSeed{Linked: emailLinked}
	if currentEmail != nil {
		seed.CanonicalEmail = currentEmail.CanonicalEmail
	}
	start := time.Now()
	linked, exploration, err := detection.ExploreLinkedAccounts(*observation, history, seed, graphLookup(tx))
	if err != nil {
		return assessment{}, err
	}
	details := ExplorationDetails{exploration, float64(time.Since(start).Microseconds()) / 1000}
	logExploration(observation.AccountID, details)
	linked = detection.MergeLinkedAccounts(linked, emailLinked)

	alreadyRedeemed, err := redemptionDAO.HasApprovedRedemption(tx, observation.AccountID, promotionID)
	if err != nil {
		return assessment{}, err
	}

	redemptions, err := redemptionDAO.GetRedemptionStatusesByAccounts(tx, detection.LinkedAccountIDs(linked), promotionID)
	if err != nil {
		return assessment{}, err
	}

	result := detection.AssessRedemption(detection.RedemptionAttempt{
		PromotionID:       promotionID,
		AlreadyRedeemed:   alreadyRedeemed,
		LinkedAccounts:    linked,
		LinkedRedemptions: redemptions,
	})
	return assessment{result, details, retrieval, emailDetails}, nil
}

// logObservationRetrieval warns when a row limit truncated the direct
// candidate retrieval: the direct links are then not exhaustive.
func logObservationRetrieval(accountID uuid.UUID, r ObservationRetrieval) {
	if len(r.Truncated) > 0 {
		log.Printf("WARNING observation retrieval truncated (tiers %s, limits %+v, account %s): direct links are not exhaustive; rows=%d",
			strings.Join(r.Truncated, ","), r.Limits, accountID, r.Rows)
		return
	}
	log.Printf("observation retrieval (account %s): rows=%d", accountID, r.Rows)
}

// currentEmailFeatures returns the stored email features of the account, or
// nil when it has none (account created before the backfill).
func currentEmailFeatures(tx *gorm.DB, accountID uuid.UUID) (*models.AccountEmailFeature, error) {
	features, err := emailDAO.GetEmailFeaturesByAccountID(tx, accountID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return features, err
}

// findEmailLinkedAccounts retrieves the email candidates of the current
// account and keeps those the detection engine links. Without stored
// features, email correlation is skipped (and reported).
func findEmailLinkedAccounts(tx *gorm.DB, accountID uuid.UUID, current *models.AccountEmailFeature) ([]detection.LinkedAccount, EmailDetails, error) {
	retrieval := EmailRetrieval{FeaturesMissing: current == nil, Limit: detection.MaxEmailCandidates}
	if current == nil {
		return []detection.LinkedAccount{}, EmailDetails{Retrieval: retrieval}, nil
	}

	start := time.Now()
	stored, truncated, err := emailDAO.GetEmailCandidates(tx, current, detection.MaxEmailCandidates)
	if err != nil {
		return nil, EmailDetails{}, err
	}

	candidates := make([]detection.EmailCandidate, 0, len(stored))
	for _, c := range stored {
		candidates = append(candidates, detection.EmailCandidate{AccountID: c.AccountID, Features: emailDAO.ToFeatures(c)})
	}
	features := emailDAO.ToFeatures(*current)
	linked := detection.FindEmailLinkedAccounts(accountID, features, candidates)

	retrieval.Candidates, retrieval.Linked, retrieval.Truncated = len(candidates), len(linked), truncated
	retrieval.ElapsedMs = float64(time.Since(start).Microseconds()) / 1000
	return linked, EmailDetails{Features: &features, Retrieval: retrieval}, nil
}

// logEmailRetrieval records the email candidate retrieval, and warns when
// the limit truncated it: weaker candidates were then not compared.
func logEmailRetrieval(accountID uuid.UUID, r EmailRetrieval) {
	switch {
	case r.FeaturesMissing:
		log.Printf("WARNING email correlation skipped (account %s): no email features stored; run the backfill", accountID)
	case r.Truncated:
		log.Printf("WARNING email candidate retrieval truncated at %d weaker candidates (account %s): candidates are not exhaustive; candidates=%d linked=%d elapsed=%.1fms",
			r.Limit, accountID, r.Candidates, r.Linked, r.ElapsedMs)
	default:
		log.Printf("email candidate retrieval (account %s): candidates=%d linked=%d elapsed=%.1fms",
			accountID, r.Candidates, r.Linked, r.ElapsedMs)
	}
}

// graphLookup lets the detection engine expand the account graph through
// the observation and email DAOs (batch queries), inside the redemption
// transaction.
func graphLookup(tx *gorm.DB) detection.GraphLookup {
	return detection.GraphLookup{
		ObservationsByAccounts: func(accountIDs []uuid.UUID) ([]models.Observation, bool, error) {
			return observationDAO.GetObservationsByAccountIDs(tx, accountIDs, detection.MaxGraphObservations)
		},
		ObservationsByIdentifiers: func(deviceCookieIDs, localStorageIDs []uuid.UUID) ([]models.Observation, bool, error) {
			return observationDAO.GetObservationsByIdentifiers(tx, deviceCookieIDs, localStorageIDs, detection.MaxGraphObservations)
		},
		EmailsByAccounts: func(accountIDs []uuid.UUID) ([]models.AccountEmailFeature, error) {
			return emailDAO.GetCanonicalEmailsByAccountIDs(tx, accountIDs)
		},
		AccountsByEmails: func(canonicalEmails []string) ([]models.AccountEmailFeature, error) {
			return emailDAO.GetAccountsByCanonicalEmails(tx, canonicalEmails)
		},
	}
}

// logExploration records the cost of the graph exploration, and warns when
// a limit truncated it: its linked accounts are then not exhaustive.
func logExploration(accountID uuid.UUID, e ExplorationDetails) {
	if e.Truncated {
		log.Printf("WARNING graph exploration truncated by %s (account %s): linked accounts are not exhaustive; queries=%d identifiers=%d canonical_emails=%d elapsed=%.1fms",
			e.TruncatedBy, accountID, e.Queries, e.IdentifierLookups, e.CanonicalEmailLookups, e.ElapsedMs)
		return
	}
	log.Printf("graph exploration (account %s): queries=%d identifiers=%d canonical_emails=%d elapsed=%.1fms",
		accountID, e.Queries, e.IdentifierLookups, e.CanonicalEmailLookups, e.ElapsedMs)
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
		Scoring:                 result.Scoring,
		Reasons:                 result.Reasons,
		PotentialLinkedAccounts: linked,
		Exploration:             outcome.exploration,
		Observations:            outcome.observations,
		Email:                   outcome.email,
	}, nil
}
