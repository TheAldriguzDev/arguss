package detection

import (
	"math"
	"slices"
)

// ScoringPolicyVersion names the scoring policy that produced a result. It
// is stored with the evidence, so persisted results stay interpretable after
// the parameters change.
const ScoringPolicyVersion = "weighted-logistic-v1"

// Family groups dependent signals. Signals of one family derive from the same
// source (both persistent identifiers are set by the same browser, visitor ID
// and device hash read the same device), so they are combined inside the
// family first; families are then combined by the weighted model below.
type Family string

// Signal families, in reporting order.
const (
	FamilyPersistent Family = "persistent_identifiers"
	FamilyDevice     Family = "device_fingerprint"
	FamilyEmail      Family = "email"
	FamilyNetwork    Family = "network"
	FamilyAddress    Family = "shipping_address"
)

// families lists the families in reporting order.
var families = []Family{FamilyPersistent, FamilyDevice, FamilyEmail, FamilyNetwork, FamilyAddress}

// Pairwise correlation model: z = bias + sum(weight[k] * feature[k]),
// correlation = 100 * sigmoid(z). It has the functional form of logistic
// regression, but the parameters are chosen by hand from the desired
// behaviour (detection.md lists the resulting scores): it is not trained and
// its output is a heuristic correlation strength, not a calibrated
// probability. Every weight is positive, so additional evidence never lowers
// the score.
const (
	// Baseline of an account with no evidence; never used alone, since no
	// qualifying evidence scores 0.
	ModelBias = -3.0
	// One identifier: 86.7; both: 97.1.
	PersistentWeight = 6.5
	// Canonical email: 95.3; handle 75.1; stem + numbers 68.8; tokens 53.9;
	// stem 46.1; fuzzy 24.9-53.9.
	EmailWeight = 6.0
	// Visitor ID + device hash: 62.2; visitor ID only 45.0; hash only 16.8.
	DeviceWeight = 3.5
	// Shipping address alone: 40.1, below the review threshold (households).
	AddressWeight = 2.6
	// IP + headers add at most 0.4 to z: supporting evidence only. Identical
	// headers alone add 0.2: enough to separate ties, never to turn a
	// sub-threshold email handle match (75.1) into a review (78.7).
	NetworkWeight = 0.4
)

// modelWeights maps each family to its weight.
var modelWeights = map[Family]float64{
	FamilyPersistent: PersistentWeight,
	FamilyDevice:     DeviceWeight,
	FamilyEmail:      EmailWeight,
	FamilyNetwork:    NetworkWeight,
	FamilyAddress:    AddressWeight,
}

// Family feature values in [0, 1]. Both members of a family score more than
// one, but less than two independent signals would.
const (
	// One persistent identifier (cookie or local storage); both score 1.
	SinglePersistentFeature = 0.75
	// Visitor ID only, or device hash only; both score 1. The visitor ID is
	// the stronger one: it uses many more components than the device hash.
	VisitorOnlyFeature = 0.8
	HashOnlyFeature    = 0.4
	// Each network signal (IP, HTTP headers); both score 1.
	NetworkSignalFeature = 0.5
)

// FamilyTerm is the contribution of one family to the pairwise model.
type FamilyTerm struct {
	Family       Family  `json:"family"`
	Feature      float64 `json:"feature"`
	Weight       float64 `json:"weight"`
	Contribution float64 `json:"contribution"`
}

// CorrelationBreakdown explains the correlation score of a linked account.
// DirectScore is the pairwise model over the evidence shared directly with
// the current account (0 without qualifying evidence); IndirectScore is the
// graph path score of an indirect account. Score is the strongest of the two,
// never their sum; Selected names it ("direct" or "indirect").
type CorrelationBreakdown struct {
	Policy        string       `json:"policy"`
	Families      []FamilyTerm `json:"families"`
	Bias          float64      `json:"bias"`
	Z             float64      `json:"z"`
	DirectScore   float64      `json:"directScore"`
	IndirectScore float64      `json:"indirectScore,omitempty"`
	Selected      string       `json:"selected"`
	Score         float64      `json:"score"`
}

// Sources of the selected correlation score.
const (
	SelectedDirect   = "direct"
	SelectedIndirect = "indirect"
)

// familyFeatures returns the feature of each family for a linked account,
// from its matching signals and email evidence.
func familyFeatures(account LinkedAccount) map[Family]float64 {
	has := func(s Signal) bool { return slices.Contains(account.MatchingSignals, s) }
	return map[Family]float64{
		FamilyPersistent: pairFeature(has(SignalDeviceCookieID), has(SignalLocalStorageID), SinglePersistentFeature, SinglePersistentFeature),
		FamilyDevice:     pairFeature(has(SignalFingerprintID), has(SignalDeviceHash), VisitorOnlyFeature, HashOnlyFeature),
		FamilyEmail:      emailFeature(account),
		FamilyNetwork:    pairFeature(has(SignalIPAddress), has(SignalHTTPHeaders), NetworkSignalFeature, NetworkSignalFeature),
		FamilyAddress:    boolFeature(has(SignalShippingAddress)),
	}
}

// pairFeature combines the two signals of a family: 1 when both match, the
// given value when only one does, 0 otherwise.
func pairFeature(a, b bool, onlyA, onlyB float64) float64 {
	switch {
	case a && b:
		return 1
	case a:
		return onlyA
	case b:
		return onlyB
	}
	return 0
}

// emailFeature is the strongest email evidence relative to a canonical match
// (canonical 1, handle 0.68, ..., fuzzy 0.32-0.53). Email signals derive from
// one address, so only the strongest counts (see emailScore).
func emailFeature(account LinkedAccount) float64 {
	return float64(emailEvidenceScore(account)) / CanonicalEmailScore
}

// boolFeature is 1 for a matching signal, 0 otherwise.
func boolFeature(match bool) float64 {
	if match {
		return 1
	}
	return 0
}

// hasQualifyingEvidence reports whether any family other than network is
// present. Network metadata is shared by unrelated people: it never
// establishes a correlation on its own.
func hasQualifyingEvidence(features map[Family]float64) bool {
	for family, value := range features {
		if family != FamilyNetwork && value > 0 {
			return true
		}
	}
	return false
}

// sigmoid is the logistic function 1 / (1 + e^-z).
func sigmoid(z float64) float64 {
	return 1 / (1 + math.Exp(-z))
}

// correlate scores the pairwise evidence of a linked account with the
// weighted model, then keeps the stronger of it and its indirect path score.
func correlate(account LinkedAccount) CorrelationBreakdown {
	features := familyFeatures(account)
	b := CorrelationBreakdown{Policy: ScoringPolicyVersion, Families: []FamilyTerm{}, Bias: ModelBias, Z: ModelBias}
	for _, family := range families {
		term := FamilyTerm{Family: family, Feature: features[family], Weight: modelWeights[family]}
		term.Contribution = term.Feature * term.Weight
		b.Z += term.Contribution
		b.Families = append(b.Families, term)
	}
	if hasQualifyingEvidence(features) {
		b.DirectScore = MaxScore * sigmoid(b.Z)
	}

	b.Selected, b.Score = SelectedDirect, b.DirectScore
	if account.CorrelationType == CorrelationIndirect {
		b.IndirectScore = pathScore(account.PathEvidence)
		if b.IndirectScore > b.DirectScore {
			b.Selected, b.Score = SelectedIndirect, b.IndirectScore
		}
	}
	return b
}
