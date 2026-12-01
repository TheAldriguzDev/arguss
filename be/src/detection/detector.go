// Package detection implements the Argus promotion abuse detection engine.
// It is pure: it receives the data retrieved by the application layer and
// returns a deterministic result, without database or HTTP access.
package detection

import (
	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Machine-readable reason codes and their human-readable descriptions.
const (
	ReasonDuplicateRedemption             = "duplicate_redemption"
	ReasonLinkedAccountPreviousRedemption = "linked_account_previous_redemption"
	ReasonIndirectLinkedAccountRedemption = "indirectly_linked_account_previous_redemption"
	duplicateRedemptionDescription        = "This account has already redeemed this promotion."
	linkedRedemptionDescription           = "A potentially linked account has already redeemed this promotion."
	indirectRedemptionDescription         = "An indirectly linked account has already redeemed this promotion."
)

// Reason explains a contribution to the decision. The account is set only
// for reasons involving a linked account: with its matching signals when
// directly linked, with its depth and path when indirectly linked.
type Reason struct {
	Code             string      `json:"code"`
	Description      string      `json:"description"`
	MatchedAccountID *uuid.UUID  `json:"matchedAccountId,omitempty"`
	MatchingSignals  []Signal    `json:"matchingSignals,omitempty"`
	Depth            int         `json:"depth,omitempty"`
	Path             []uuid.UUID `json:"path,omitempty"`
}

// RedemptionAttempt is the input of the risk assessment.
type RedemptionAttempt struct {
	PromotionID uuid.UUID
	// The current account already has an approved redemption of the promotion.
	AlreadyRedeemed bool
	// Output of ExploreLinkedAccounts (or FindLinkedAccounts).
	LinkedAccounts []LinkedAccount
	// Redemptions of the linked accounts. Only the approved ones of
	// PromotionID are considered; any other redemption is ignored.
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
// and decides its status. The risk score is the highest score of a single
// linked account that already redeemed the promotion: scores are never summed
// across accounts. Linked accounts are always reported, even when they add no
// risk or the redemption is denied.
func AssessRedemption(attempt RedemptionAttempt) Result {
	redeemed := approvedAccounts(attempt.LinkedRedemptions, attempt.PromotionID)
	reasons := []Reason{}
	riskScore := 0

	if attempt.AlreadyRedeemed {
		reasons = append(reasons, Reason{
			Code:        ReasonDuplicateRedemption,
			Description: duplicateRedemptionDescription,
		})
	}

	for _, account := range attempt.LinkedAccounts {
		if !redeemed[account.AccountID] {
			continue
		}
		riskScore = max(riskScore, accountScore(account))
		reasons = append(reasons, linkedRedemptionReason(account))
	}

	linked := attempt.LinkedAccounts
	if linked == nil {
		linked = []LinkedAccount{}
	}

	return Result{
		RiskScore:               riskScore,
		Status:                  decide(riskScore, attempt.AlreadyRedeemed),
		Reasons:                 reasons,
		PotentialLinkedAccounts: linked,
	}
}

// approvedAccounts returns the accounts with an approved redemption of the
// promotion. Pending, denied and other promotions' redemptions are ignored.
func approvedAccounts(redemptions []models.Redemption, promotionID uuid.UUID) map[uuid.UUID]bool {
	accounts := map[uuid.UUID]bool{}
	for _, redemption := range redemptions {
		if redemption.PromotionID == promotionID && redemption.Status == StatusApproved {
			accounts[redemption.AccountID] = true
		}
	}
	return accounts
}

// linkedRedemptionReason explains the risk added by a linked account that
// already redeemed the promotion. An indirect reason names the path, never
// signals, since the account shares none with the current one.
func linkedRedemptionReason(account LinkedAccount) Reason {
	id := account.AccountID
	if account.CorrelationType == CorrelationIndirect {
		return Reason{
			Code:             ReasonIndirectLinkedAccountRedemption,
			Description:      indirectRedemptionDescription,
			MatchedAccountID: &id,
			Depth:            account.Depth,
			Path:             account.Path,
		}
	}
	return Reason{
		Code:             ReasonLinkedAccountPreviousRedemption,
		Description:      linkedRedemptionDescription,
		MatchedAccountID: &id,
		MatchingSignals:  account.MatchingSignals,
	}
}
