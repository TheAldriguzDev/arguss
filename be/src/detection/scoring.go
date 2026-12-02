package detection

import (
	"math"
	"slices"

	"argus_be/src/signals/email"
)

// Heuristic correlation scores (0-100), not calibrated probabilities. A
// linked account adds promotion abuse risk only through a previous redemption
// of the same promotion (see the status weights below). Pairwise evidence is
// scored by the weighted model in model.go.

const (
	// Upper bound of every score.
	MaxScore = 100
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

// Graph edge scores: only persistent identifiers and exact canonical emails
// are traversable edges. Fingerprint, network, address and weaker email
// evidence never strengthen an edge. An edge supported by several signals
// keeps the strongest score, never a sum.
const (
	BothIdentifiersEdgeScore  = 100
	SingleIdentifierEdgeScore = 80
	CanonicalEmailEdgeScore   = CanonicalEmailScore
)

// Hop penalty of an indirect path: pathScore = PathHopPenalty^(depth-1) *
// min(edge scores), i.e. 0.9 * weakest edge at depth 2. A heuristic, not a
// calibrated probability.
const PathHopPenalty = 0.9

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

// Account multiplicity: several distinct correlated accounts with a relevant
// previous redemption raise the risk above the strongest one, with
// diminishing returns:
//
//	effectiveCount    = sum(riskContribution / 100) over the other qualifying accounts
//	multiplicityBonus = min(MaxMultiplicityBonus, MultiplicityAlpha * log2(1 + effectiveCount))
//	finalRisk         = min(100, baseRisk + multiplicityBonus)
//
// An account qualifies only with an approved or pending_review redemption of
// the promotion and a correlation of at least MultiplicityMinCorrelation: the
// same strength that sends an attempt to review on its own. Clusters linked
// only by fingerprint, address or network evidence stay below it (at most
// 71 for visitor ID + device hash + IP + headers), so they never add a bonus.
const (
	MultiplicityAlpha          = 5.0
	MaxMultiplicityBonus       = 15.0
	MultiplicityMinCorrelation = ReviewThreshold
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

// edgeScore is the correlation strength of a graph edge: its strongest
// traversable evidence (both identifiers 100, canonical email 95, one
// identifier 80), 0 when it has none. Same rule at every hop.
func edgeScore(signals []Signal) int {
	score := 0
	switch countIdentifiers(signals) {
	case 2:
		score = BothIdentifiersEdgeScore
	case 1:
		score = SingleIdentifierEdgeScore
	}
	if slices.Contains(signals, SignalCanonicalEmail) {
		score = max(score, CanonicalEmailEdgeScore)
	}
	return score
}

// countIdentifiers counts the persistent identifiers among the signals.
func countIdentifiers(signals []Signal) int {
	count := 0
	for _, signal := range signals {
		if signal == SignalDeviceCookieID || signal == SignalLocalStorageID {
			count++
		}
	}
	return count
}

// pathScore is the indirect correlation score of a path, the same for every
// edge type: PathHopPenalty^(hops-1) * min(edge scores). 0 without steps.
func pathScore(steps []PathStep) float64 {
	if len(steps) == 0 {
		return 0
	}
	weakest := steps[0].Score
	for _, step := range steps[1:] {
		weakest = min(weakest, step.Score)
	}
	return math.Pow(PathHopPenalty, float64(len(steps)-1)) * float64(weakest)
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
