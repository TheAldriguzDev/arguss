// Package detection implements the Argus promotion abuse detection engine.
// It is pure: it receives the data retrieved by the application layer and
// returns a deterministic result, without database or HTTP access.
package detection

import (
	"math"
	"slices"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Machine-readable reason codes. A linked account's reason names the family
// of evidence giving its correlation score (browser, indirect browser path,
// email, mixed-signal path) and its relevant previous redemption of the
// promotion (approved, or pending_review: a previous suspicious attempt, not
// confirmed abuse).
const (
	ReasonDuplicateRedemption = "duplicate_redemption"
	// Previously approved redemption.
	ReasonLinkedAccountPreviousRedemption    = "linked_account_previous_redemption"
	ReasonIndirectLinkedAccountRedemption    = "indirectly_linked_account_previous_redemption"
	ReasonEmailLinkedAccountRedemption       = "email_linked_account_previous_redemption"
	ReasonMixedSignalLinkedAccountRedemption = "mixed_signal_linked_account_previous_redemption"
	// Previous redemption attempt pending review.
	ReasonLinkedAccountPendingReview            = "linked_account_previous_pending_review"
	ReasonIndirectLinkedAccountPendingReview    = "indirectly_linked_account_previous_pending_review"
	ReasonEmailLinkedAccountPendingReview       = "email_linked_account_previous_pending_review"
	ReasonMixedSignalLinkedAccountPendingReview = "mixed_signal_linked_account_previous_pending_review"
	// Several distinct correlated accounts with a relevant previous redemption.
	ReasonMultipleLinkedAccounts   = "multiple_linked_accounts_previous_redemption"
	duplicateRedemptionDescription = "This account has already redeemed this promotion."
	multipleAccountsDescription    = "Several distinct correlated accounts have redeemed this promotion or have an attempt pending review: the risk is raised above the strongest one (multiplicity bonus)."
)

// reasonFamily is the evidence family of a linked account's reason, with its
// codes and the subject of its descriptions.
type reasonFamily struct {
	approved, pendingReview, subject string
}

var (
	linkedFamily   = reasonFamily{ReasonLinkedAccountPreviousRedemption, ReasonLinkedAccountPendingReview, "A potentially linked account"}
	indirectFamily = reasonFamily{ReasonIndirectLinkedAccountRedemption, ReasonIndirectLinkedAccountPendingReview, "An indirectly linked account"}
	emailFamily    = reasonFamily{ReasonEmailLinkedAccountRedemption, ReasonEmailLinkedAccountPendingReview, "An account with a matching or similar email address"}
	mixedFamily    = reasonFamily{ReasonMixedSignalLinkedAccountRedemption, ReasonMixedSignalLinkedAccountPendingReview,
		"An account linked through a mixed-signal path (canonical email and browser identifiers)"}
)

// Endings of the descriptions, by previous redemption status.
const (
	approvedDescription      = " has already redeemed this promotion."
	pendingReviewDescription = " has a previous attempt to redeem this promotion pending review (a suspicious attempt, not confirmed abuse)."
)

// Reason explains a contribution to the decision. The account is set only
// for reasons involving a linked account, with its correlation score (Score):
// with its matching signals when directly linked (browser or email), with its
// depth, path, path evidence and path score when indirectly linked, and with
// its email evidence when the emails match. The code names the evidence family
// giving the score and the previous redemption status; the status weight
// turns the correlation score into the risk contribution. The multiplicity
// reason has no account: it carries the risk scoring summary instead.
type Reason struct {
	Code                     string         `json:"code"`
	Description              string         `json:"description"`
	MatchedAccountID         *uuid.UUID     `json:"matchedAccountId,omitempty"`
	MatchingSignals          []Signal       `json:"matchingSignals,omitempty"`
	Depth                    int            `json:"depth,omitempty"`
	Path                     []uuid.UUID    `json:"path,omitempty"`
	PathEvidence             []PathStep     `json:"pathEvidence,omitempty"`
	PathScore                int            `json:"pathScore,omitempty"`
	Score                    int            `json:"score,omitempty"`
	EmailEvidence            *EmailEvidence `json:"emailEvidence,omitempty"`
	PreviousRedemptionStatus string         `json:"previousRedemptionStatus,omitempty"`
	StatusWeight             float64        `json:"statusWeight,omitempty"`
	RiskContribution         int            `json:"riskContribution,omitempty"`
	Scoring                  *RiskScoring   `json:"scoring,omitempty"`
}

// RedemptionAttempt is the input of the risk assessment.
type RedemptionAttempt struct {
	PromotionID uuid.UUID
	// The current account already has an approved redemption of the promotion.
	AlreadyRedeemed bool
	// Output of MergeLinkedAccounts (or ExploreLinkedAccounts,
	// FindLinkedAccounts, FindEmailLinkedAccounts). Never the current account.
	LinkedAccounts []LinkedAccount
	// Previous redemptions of the linked accounts (only AccountID, PromotionID
	// and Status are used). Only those of PromotionID are considered; per
	// account, approved takes precedence over pending_review, then denied.
	// The current attempt is not stored yet, so it is never among them.
	LinkedRedemptions []models.Redemption
}

// Result is the outcome of the risk assessment. Slices are never nil, so
// they serialize as [] into the redemption's JSONB columns. RiskScore is
// Scoring.FinalRisk rounded.
type Result struct {
	RiskScore               int             `json:"riskScore"`
	Status                  string          `json:"status"`
	Reasons                 []Reason        `json:"reasons"`
	PotentialLinkedAccounts []LinkedAccount `json:"potentialLinkedAccounts"`
	Scoring                 RiskScoring     `json:"scoring"`
}

// RiskScoring explains the promotion abuse risk: the strongest single
// contribution (BaseRisk, from BaseAccountID), plus the multiplicity bonus of
// the other qualifying accounts (QualifyingAccounts, excluding the base
// account, whose contributions sum to EffectiveCount), capped at 100. Values
// keep full precision; only the result's RiskScore is rounded.
type RiskScoring struct {
	Policy               string      `json:"policy"`
	BaseRisk             float64     `json:"baseRisk"`
	BaseAccountID        *uuid.UUID  `json:"baseAccountId,omitempty"`
	QualifyingAccounts   int         `json:"qualifyingAccounts"`
	QualifyingAccountIDs []uuid.UUID `json:"qualifyingAccountIds"`
	EffectiveCount       float64     `json:"effectiveCount"`
	Alpha                float64     `json:"alpha"`
	MaxBonus             float64     `json:"maxBonus"`
	MinCorrelation       float64     `json:"minCorrelation"`
	MultiplicityBonus    float64     `json:"multiplicityBonus"`
	FinalRisk            float64     `json:"finalRisk"`
}

// riskCandidate is a linked account with a relevant previous redemption.
type riskCandidate struct {
	accountID                 uuid.UUID
	correlation, contribution float64
}

// AssessRedemption computes the promotion abuse risk of a redemption attempt
// and decides its status. Each distinct linked account gets its correlation
// score (the weighted model over its direct evidence, or its indirect path
// score if stronger, see correlate) and its relevant previous redemption of
// the promotion; its risk contribution is the correlation score times the
// status weight (approved 1.0, pending_review 0.9, denied or none 0). The
// risk score is the highest contribution plus the bounded multiplicity bonus
// of the other qualifying accounts (see scoreRisk), rounded only at the end.
// It is never built on the risk scores or reasons of previous assessments.
// Linked accounts are always reported, even when they add no risk or the
// redemption is denied.
func AssessRedemption(attempt RedemptionAttempt) Result {
	statuses := previousStatuses(attempt.LinkedRedemptions, attempt.PromotionID)
	linked := make([]LinkedAccount, 0, len(attempt.LinkedAccounts))
	reasons := []Reason{}
	candidates := []riskCandidate{}
	seen := map[uuid.UUID]bool{}

	if attempt.AlreadyRedeemed {
		reasons = append(reasons, Reason{
			Code:        ReasonDuplicateRedemption,
			Description: duplicateRedemptionDescription,
		})
	}

	for _, account := range attempt.LinkedAccounts {
		if seen[account.AccountID] {
			continue
		}
		seen[account.AccountID] = true

		correlation := correlate(account)
		status := statuses[account.AccountID]
		if status == "" {
			status = StatusNone
		}
		weight := statusWeight(status)
		contribution := correlation.Score * weight

		account.Correlation = &correlation
		account.CorrelationScore = roundScore(correlation.Score)
		account.PreviousRedemptionStatus, account.StatusWeight = status, weight
		account.RiskContribution = roundScore(contribution)
		linked = append(linked, account)

		if weight == 0 {
			continue
		}
		candidates = append(candidates, riskCandidate{account.AccountID, correlation.Score, contribution})
		reasons = append(reasons, linkedRedemptionReason(account))
	}

	scoring := scoreRisk(candidates)
	if scoring.MultiplicityBonus > 0 {
		reasons = append(reasons, Reason{Code: ReasonMultipleLinkedAccounts, Description: multipleAccountsDescription, Scoring: &scoring})
	}

	riskScore := roundScore(scoring.FinalRisk)
	return Result{
		RiskScore:               riskScore,
		Status:                  decide(riskScore, attempt.AlreadyRedeemed),
		Reasons:                 reasons,
		PotentialLinkedAccounts: linked,
		Scoring:                 scoring,
	}
}

// scoreRisk combines the risk contributions: the strongest one is the base
// risk (first on ties); every other account whose correlation reaches
// MultiplicityMinCorrelation adds its contribution / 100 to the effective
// count, which gives the multiplicity bonus. Without candidates it is 0.
func scoreRisk(candidates []riskCandidate) RiskScoring {
	s := RiskScoring{
		Policy:               ScoringPolicyVersion,
		QualifyingAccountIDs: []uuid.UUID{},
		Alpha:                MultiplicityAlpha,
		MaxBonus:             MaxMultiplicityBonus,
		MinCorrelation:       MultiplicityMinCorrelation,
	}
	base := -1
	for i, c := range candidates {
		if base < 0 || c.contribution > candidates[base].contribution {
			base = i
		}
	}
	if base < 0 {
		return s
	}

	s.BaseRisk = candidates[base].contribution
	s.BaseAccountID = &candidates[base].accountID
	for i, c := range candidates {
		if i == base || c.correlation < MultiplicityMinCorrelation {
			continue
		}
		s.EffectiveCount += c.contribution / MaxScore
		s.QualifyingAccountIDs = append(s.QualifyingAccountIDs, c.accountID)
	}
	s.QualifyingAccounts = len(s.QualifyingAccountIDs)
	s.MultiplicityBonus = multiplicityBonus(s.EffectiveCount)
	s.FinalRisk = min(MaxScore, s.BaseRisk+s.MultiplicityBonus)
	return s
}

// multiplicityBonus is the bounded, logarithmic bonus of an effective count
// of additional accounts: 0 for none, diminishing returns, at most
// MaxMultiplicityBonus.
func multiplicityBonus(effectiveCount float64) float64 {
	return min(MaxMultiplicityBonus, MultiplicityAlpha*math.Log2(1+effectiveCount))
}

// previousStatuses returns, per account, the most relevant status of its
// previous redemptions of the promotion: approved, then pending_review, then
// denied. Repeated attempts never add weight; other promotions are ignored.
func previousStatuses(redemptions []models.Redemption, promotionID uuid.UUID) map[uuid.UUID]string {
	statuses := map[uuid.UUID]string{}
	for _, redemption := range redemptions {
		if redemption.PromotionID != promotionID || statusRank(redemption.Status) == 0 {
			continue
		}
		if statusRank(redemption.Status) > statusRank(statuses[redemption.AccountID]) {
			statuses[redemption.AccountID] = redemption.Status
		}
	}
	return statuses
}

// linkedRedemptionReason explains the risk added by a linked account with a
// previous approved or pending_review redemption. Its family is mixed-signal
// (indirect path with a canonical email edge) or indirect (browser-only path)
// when the path score is selected, email when the selected direct evidence is
// only email, otherwise direct. Indirect and mixed reasons name the path and its evidence; they
// list signals only when they come from the email (the account shares no
// browser identifier with the current one).
func linkedRedemptionReason(account LinkedAccount) Reason {
	id := account.AccountID
	reason := Reason{
		MatchedAccountID:         &id,
		MatchingSignals:          account.MatchingSignals,
		Score:                    account.CorrelationScore,
		EmailEvidence:            account.EmailEvidence,
		PreviousRedemptionStatus: account.PreviousRedemptionStatus,
		StatusWeight:             account.StatusWeight,
		RiskContribution:         account.RiskContribution,
	}
	if account.CorrelationType == CorrelationIndirect {
		reason.Depth, reason.Path = account.Depth, account.Path
		reason.PathEvidence, reason.PathScore = account.PathEvidence, account.PathScore
	}

	family := linkedFamily
	switch {
	case account.Correlation.Selected == SelectedIndirect && isMixedPath(account.PathEvidence):
		family, reason.MatchingSignals = mixedFamily, nil
	case account.Correlation.Selected == SelectedIndirect:
		family, reason.MatchingSignals = indirectFamily, nil
	case !hasBrowserSignal(account.MatchingSignals):
		family = emailFamily
	}

	reason.Code, reason.Description = family.approved, family.subject+approvedDescription
	if account.PreviousRedemptionStatus == StatusPendingReview {
		reason.Code, reason.Description = family.pendingReview, family.subject+pendingReviewDescription
	}
	return reason
}

// hasBrowserSignal reports whether any signal is a browser signal (shared
// observation data rather than email evidence).
func hasBrowserSignal(signals []Signal) bool {
	for _, m := range matchers {
		if slices.Contains(signals, m.signal) {
			return true
		}
	}
	return false
}
