// Package detection implements the Argus promotion abuse detection engine.
// It is pure: it receives the data retrieved by the application layer and
// returns a deterministic result, without database or HTTP access.
package detection

import (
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
	duplicateRedemptionDescription              = "This account has already redeemed this promotion."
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
// turns the correlation score into the risk contribution.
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
// they serialize as [] into the redemption's JSONB columns.
type Result struct {
	RiskScore               int             `json:"riskScore"`
	Status                  string          `json:"status"`
	Reasons                 []Reason        `json:"reasons"`
	PotentialLinkedAccounts []LinkedAccount `json:"potentialLinkedAccounts"`
}

// AssessRedemption computes the promotion abuse risk of a redemption attempt
// and decides its status. Each linked account gets its correlation score
// (strongest of its graph and email evidence) and its relevant previous
// redemption of the promotion; its risk contribution is the correlation score
// times the status weight (approved 1.0, pending_review 0.9, denied or none
// 0). The risk score is the highest contribution of a single linked account,
// rounded only at the end: never a sum across accounts or evidence families,
// and never built on the risk scores or reasons of previous assessments.
// Linked accounts are always reported, even when they add no risk or the
// redemption is denied.
func AssessRedemption(attempt RedemptionAttempt) Result {
	statuses := previousStatuses(attempt.LinkedRedemptions, attempt.PromotionID)
	linked := make([]LinkedAccount, 0, len(attempt.LinkedAccounts))
	reasons := []Reason{}
	risk := 0.0

	if attempt.AlreadyRedeemed {
		reasons = append(reasons, Reason{
			Code:        ReasonDuplicateRedemption,
			Description: duplicateRedemptionDescription,
		})
	}

	for _, account := range attempt.LinkedAccounts {
		correlation := correlationScore(account)
		status := statuses[account.AccountID]
		if status == "" {
			status = StatusNone
		}
		weight := statusWeight(status)
		contribution := correlation * weight

		account.CorrelationScore = roundScore(correlation)
		account.PreviousRedemptionStatus, account.StatusWeight = status, weight
		account.RiskContribution = roundScore(contribution)
		linked = append(linked, account)

		if weight == 0 {
			continue
		}
		risk = max(risk, contribution)
		reasons = append(reasons, linkedRedemptionReason(account))
	}

	riskScore := roundScore(risk)
	return Result{
		RiskScore:               riskScore,
		Status:                  decide(riskScore, attempt.AlreadyRedeemed),
		Reasons:                 reasons,
		PotentialLinkedAccounts: linked,
	}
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
// previous approved or pending_review redemption. Its family is email when
// the email evidence is stronger than the graph one, otherwise mixed-signal
// (indirect path with a canonical email edge), indirect (browser-only path)
// or direct. Indirect and mixed reasons name the path and its evidence; they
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
	case float64(emailEvidenceScore(account)) > graphScore(account):
		family = emailFamily
	case account.CorrelationType == CorrelationIndirect && isMixedPath(account.PathEvidence):
		family, reason.MatchingSignals = mixedFamily, nil
	case account.CorrelationType == CorrelationIndirect:
		family, reason.MatchingSignals = indirectFamily, nil
	}

	reason.Code, reason.Description = family.approved, family.subject+approvedDescription
	if account.PreviousRedemptionStatus == StatusPendingReview {
		reason.Code, reason.Description = family.pendingReview, family.subject+pendingReviewDescription
	}
	return reason
}
