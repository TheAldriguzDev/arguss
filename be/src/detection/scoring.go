package detection

import (
	"math"
	"slices"

	"argus_be/src/signals/email"
)

// Heuristic correlation scores (0-100), not calibrated probabilities. A
// linked account adds promotion abuse risk only through a previous redemption
// of the same promotion (see the status weights below).

// weights is the correlation added by each signal shared with a linked
// account. Either persistent identifier alone reaches the review threshold;
// fingerprint, address and network signals must corroborate each other.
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
	// The account is only reached through other linked accounts by browser
	// identifiers. Weaker evidence than any direct match, whatever the signals
	// along its path. Paths with a canonical email edge use pathScore instead.
	IndirectLinkScore = 50
	// Scores from this value on are sent to manual review.
	ReviewThreshold = 80
)

// Heuristic email correlation scores (0-100), not calibrated probabilities.
// The email score of an account is its strongest applicable evidence: the
// signals derive from the same address, so they are never summed. Numeric
// compatibility alone, the same domain alone and disposable providers score 0.
const (
	// Same address once the provider's aliases are removed.
	CanonicalEmailScore = 95
	// Same normalized handle (e.g. the same handle at another provider).
	EmailHandleScore = 65
	// Same alphabetic stem and compatible numbers (1969 and 69).
	EmailStemNumericScore = 60
	// Same alphabetic tokens in any order (marco.rossi, rossi.marco).
	EmailTokenScore = 50
	// Same alphabetic stem.
	EmailStemScore = 45
	// Fuzzy handle or stem similarity, mapped linearly from
	// email.FuzzySimilarityThreshold (0.8 -> 30) to an exact match (1 -> 50).
	FuzzyEmailMinScore = 30
	FuzzyEmailMaxScore = 50
	// Minimum email score for an account to be potentially linked.
	EmailCorrelationThreshold = FuzzyEmailMinScore
)

// Explanations of the strongest email evidence.
const (
	canonicalEmailExplanation = "Same canonical email address once the provider's aliases (Gmail dots, plus suffixes) are removed."
	emailHandleExplanation    = "Same email handle, ignoring separators, at another address."
	stemNumericExplanation    = "Same letters in the email handle with compatible numbers."
	emailTokenExplanation     = "Same name tokens in the email handle, in any order."
	emailStemExplanation      = "Same letters in the email handle."
	fuzzyEmailExplanation     = "Highly similar email handles (fuzzy match)."
	noEmailExplanation        = "No email evidence."
)

// Hop penalty of an indirect path with at least one canonical email edge:
// weakest link times MixedPathHopPenalty per hop beyond the first, i.e.
// 0.9 * min(edge scores) at depth 2. A heuristic, not a calibrated probability.
const MixedPathHopPenalty = 0.9

// Redemption statuses, matching the redemptions_status_check constraint, and
// StatusNone for a linked account without previous redemption.
const (
	StatusApproved      = "approved"
	StatusPendingReview = "pending_review"
	StatusDenied        = "denied"
	StatusNone          = "none"
)

// Weights of a linked account's previous redemption of the same promotion.
// The risk an account adds is its correlation score times this weight. A
// pending review is a previous suspicious attempt, not proof of abuse, hence
// below an approved redemption. Denied attempts (and none) add no risk.
const (
	ApprovedStatusWeight      = 1.0
	PendingReviewStatusWeight = 0.9
)

// statusWeight returns the weight of a previous redemption status.
func statusWeight(status string) float64 {
	switch status {
	case StatusApproved:
		return ApprovedStatusWeight
	case StatusPendingReview:
		return PendingReviewStatusWeight
	}
	return 0
}

// statusRank orders the statuses of an account's previous redemptions:
// approved takes precedence over pending_review, then denied.
func statusRank(status string) int {
	switch status {
	case StatusApproved:
		return 3
	case StatusPendingReview:
		return 2
	case StatusDenied:
		return 1
	}
	return 0
}

// correlationScore returns the correlation score of a linked account, in
// full precision: the maximum of its graph and email scores, never a sum.
func correlationScore(account LinkedAccount) float64 {
	return max(graphScore(account), float64(emailEvidenceScore(account)))
}

// graphScore is the score of the account's graph evidence: for direct
// accounts, the weighted sum of the signals they share; for indirect
// ones, the path score. Email accounts have no browser evidence (their
// canonical email edge is scored as email evidence).
func graphScore(account LinkedAccount) float64 {
	switch account.CorrelationType {
	case CorrelationIndirect:
		if len(account.PathEvidence) == 0 {
			return IndirectLinkScore
		}
		return pathScore(account.PathEvidence)
	case CorrelationEmail:
		return 0
	}
	return float64(weightedScore(account.MatchingSignals))
}

// weightedScore is the sum of the weights of the signals, capped at
// MaxScore. Email signals have no weight: they are scored as email evidence.
func weightedScore(signals []Signal) int {
	score := 0
	for _, signal := range signals {
		score += weights[signal]
	}
	return min(score, MaxScore)
}

// edgeScore is the correlation strength of a graph edge: its strongest
// family (browser identifiers or exact canonical email), never a sum.
func edgeScore(signals []Signal) int {
	score := weightedScore(signals)
	if slices.Contains(signals, SignalCanonicalEmail) {
		score = max(score, CanonicalEmailScore)
	}
	return score
}

// pathScore is the indirect correlation score of a path. Browser-only paths
// keep the fixed IndirectLinkScore. Paths with a canonical email edge use the
// conservative weakest link with a hop penalty:
// MixedPathHopPenalty^(hops-1) * min(edge scores).
func pathScore(steps []PathStep) float64 {
	if len(steps) == 0 {
		return 0
	}
	if !isMixedPath(steps) {
		return IndirectLinkScore
	}
	weakest := steps[0].Score
	for _, step := range steps[1:] {
		weakest = min(weakest, step.Score)
	}
	return math.Pow(MixedPathHopPenalty, float64(len(steps)-1)) * float64(weakest)
}

// isMixedPath reports whether a path has a canonical email edge.
func isMixedPath(steps []PathStep) bool {
	for _, step := range steps {
		if slices.Contains(step.MatchingSignals, SignalCanonicalEmail) {
			return true
		}
	}
	return false
}

// roundScore rounds a score to the nearest integer within [0, 100]. Only
// final values are rounded; intermediate products keep full precision.
func roundScore(score float64) int {
	return min(max(int(math.Round(score)), 0), 100)
}

// emailEvidenceScore is the email score of the account, 0 without evidence.
func emailEvidenceScore(account LinkedAccount) int {
	if account.EmailEvidence == nil {
		return 0
	}
	return account.EmailEvidence.Score
}

// emailScore returns the strongest applicable email evidence of a comparison
// with its explanation.
func emailScore(c email.Comparison) (int, string) {
	switch {
	case c.Has(email.SignalCanonicalEmail):
		return CanonicalEmailScore, canonicalEmailExplanation
	case c.Has(email.SignalHandle):
		return EmailHandleScore, emailHandleExplanation
	case c.Has(email.SignalStem) && c.Has(email.SignalNumeric):
		return EmailStemNumericScore, stemNumericExplanation
	case c.Has(email.SignalToken):
		return EmailTokenScore, emailTokenExplanation
	case c.Has(email.SignalStem):
		return EmailStemScore, emailStemExplanation
	}
	if score := fuzzyEmailScore(c); score > 0 {
		return score, fuzzyEmailExplanation
	}
	return 0, noEmailExplanation
}

// fuzzyEmailScore maps the highest similarity of the fuzzy signals present
// to [FuzzyEmailMinScore, FuzzyEmailMaxScore]; 0 without fuzzy signal.
func fuzzyEmailScore(c email.Comparison) int {
	similarity := 0.0
	if c.Has(email.SignalHandleSimilarity) {
		similarity = *c.HandleSimilarity
	}
	if c.Has(email.SignalStemSimilarity) {
		similarity = max(similarity, *c.StemSimilarity)
	}
	if similarity == 0 {
		return 0
	}
	fraction := (similarity - email.FuzzySimilarityThreshold) / (1 - email.FuzzySimilarityThreshold)
	score := FuzzyEmailMinScore + int(math.Round(fraction*(FuzzyEmailMaxScore-FuzzyEmailMinScore)))
	return min(max(score, FuzzyEmailMinScore), FuzzyEmailMaxScore)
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
