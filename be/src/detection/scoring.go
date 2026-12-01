package detection

// Heuristic risk indicators (0-100), not calibrated probabilities of abuse.
// They apply only to linked accounts that already obtained an approved
// redemption of the same promotion.

// weights is the risk added by each signal shared with a linked account.
// Either persistent identifier alone reaches the review threshold; fingerprint,
// address and network signals must corroborate each other.
var weights = map[Signal]int{
	SignalDeviceCookieID:  80,
	SignalLocalStorageID:  80,
	SignalFingerprintID:   50,
	SignalDeviceHash:      30,
	SignalShippingAddress: 40,
	SignalIPAddress:       15,
	SignalHTTPHeaders:     10,
}

const (
	// Upper bound of every score.
	MaxScore = 100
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
// already redeemed the promotion: the sum of the weights of the signals it
// shares, capped at MaxScore.
func accountScore(account LinkedAccount) int {
	score := 0
	for _, signal := range account.MatchingSignals {
		score += weights[signal]
	}
	return min(score, MaxScore)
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
