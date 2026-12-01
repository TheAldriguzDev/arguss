package detection

// Heuristic risk indicators (0-100), not calibrated probabilities of abuse.
// They apply only to linked accounts that already obtained an approved
// redemption of the same promotion.
const (
	// The account is only reached through another linked account. Weaker
	// evidence than any direct match, whatever the signals along its path.
	IndirectLinkScore = 50
	// One identifier (device cookie or local storage) matches the account.
	SingleSignalScore = 80
	// Both identifiers match the same account.
	BothSignalsScore = 100
	// Scores from this value on are sent to manual review.
	ReviewThreshold = 80
)

// Redemption statuses, matching the redemptions_status_check constraint.
const (
	StatusApproved      = "approved"
	StatusPendingReview = "pending_review"
	StatusDenied        = "denied"
)

// accountScore returns the risk contributed by a single linked account that
// already redeemed the promotion: a fixed score for indirect accounts, and
// for direct ones a score based on how many identifiers it shares.
func accountScore(account LinkedAccount) int {
	if account.CorrelationType == CorrelationIndirect {
		return IndirectLinkScore
	}
	switch len(account.MatchingSignals) {
	case 0:
		return 0
	case 1:
		return SingleSignalScore
	default:
		return BothSignalsScore
	}
}

// decide returns the redemption status. A duplicate redemption by the same
// account is a policy violation and takes precedence over the risk score.
func decide(riskScore int, alreadyRedeemed bool) string {
	if alreadyRedeemed {
		return StatusDenied
	}
	if riskScore >= ReviewThreshold {
		return StatusPendingReview
	}
	return StatusApproved
}
