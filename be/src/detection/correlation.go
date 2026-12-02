package detection

import (
	"sort"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Signal names a signal shared by two accounts.
type Signal string

// Browser matching signals, always reported in this order (email signals,
// in email.go, follow them).
const (
	SignalDeviceCookieID  Signal = "device_cookie_id"
	SignalLocalStorageID  Signal = "local_storage_id"
	SignalFingerprintID   Signal = "fingerprint_id"
	SignalDeviceHash      Signal = "device_hash"
	SignalShippingAddress Signal = "shipping_address"
	SignalIPAddress       Signal = "ip_address"
	SignalHTTPHeaders     Signal = "http_headers"
)

// matchers tell whether two observations share a signal, in reporting order.
// Supporting signals are common among unrelated users (shared networks,
// popular browsers): they strengthen a link but never create one.
var matchers = []struct {
	signal     Signal
	supporting bool
	match      func(a, b models.Observation) bool
}{
	{SignalDeviceCookieID, false, func(a, b models.Observation) bool { return same(a.DeviceCookieID, b.DeviceCookieID) }},
	{SignalLocalStorageID, false, func(a, b models.Observation) bool { return same(a.LocalStorageID, b.LocalStorageID) }},
	{SignalFingerprintID, false, sameFingerprint},
	{SignalDeviceHash, false, func(a, b models.Observation) bool { return same(a.DeviceHash, b.DeviceHash) }},
	{SignalShippingAddress, false, func(a, b models.Observation) bool { return sameAddress(a.NormalizedAddress, b.NormalizedAddress) }},
	{SignalIPAddress, true, func(a, b models.Observation) bool { return same(a.IPAddress, b.IPAddress) }},
	{SignalHTTPHeaders, true, func(a, b models.Observation) bool {
		return same(a.UserAgent, b.UserAgent) && same(a.AcceptLanguage, b.AcceptLanguage)
	}},
}

// CorrelationType tells whether a linked account shares browser identifiers
// with the current account (direct), is reached through other linked accounts
// (indirect), or is linked by email evidence only (email).
type CorrelationType string

// Correlation types.
const (
	CorrelationDirect   CorrelationType = "direct"
	CorrelationIndirect CorrelationType = "indirect"
)

// LinkedAccount is an account potentially operated by the same person as the
// current one, with the evidence that links them.
//
// MatchingSignals are the signals shared directly with the current account:
// browser identifiers, then email signals. Indirect accounts share no browser
// identifier, so theirs are only email signals, if any. Path goes from the
// current account to this one through the account graph, whose edges are
// browser identifiers and exact canonical emails (empty for accounts linked
// only by weaker email evidence); PathEvidence explains each of its steps and
// is set only for indirect accounts (a direct path has one step, whose
// evidence is the MatchingSignals). PathScore is the indirect correlation
// strength of the path. EmailEvidence is set when the emails match.
//
// CorrelationScore (rounded Correlation.Score), Correlation (the weighted
// model and path breakdown), PreviousRedemptionStatus, StatusWeight and
// RiskContribution are set by AssessRedemption: the correlation is kept
// separate from the promotion abuse risk it adds.
type LinkedAccount struct {
	AccountID                uuid.UUID             `json:"accountId"`
	CorrelationType          CorrelationType       `json:"correlationType"`
	Depth                    int                   `json:"depth"`
	MatchingSignals          []Signal              `json:"matchingSignals"`
	Path                     []uuid.UUID           `json:"path"`
	PathEvidence             []PathStep            `json:"pathEvidence,omitempty"`
	PathScore                int                   `json:"pathScore,omitempty"`
	EmailEvidence            *EmailEvidence        `json:"emailEvidence,omitempty"`
	CorrelationScore         int                   `json:"correlationScore,omitempty"`
	Correlation              *CorrelationBreakdown `json:"correlation,omitempty"`
	PreviousRedemptionStatus string                `json:"previousRedemptionStatus,omitempty"`
	StatusWeight             float64               `json:"statusWeight"`
	RiskContribution         int                   `json:"riskContribution"`
}

// PathStep is one edge of a correlation path: two accounts sharing browser
// identifiers or an exact canonical email, with the edge's correlation
// strength (its strongest signal family, never a sum).
type PathStep struct {
	FromAccountID   uuid.UUID `json:"fromAccountId"`
	ToAccountID     uuid.UUID `json:"toAccountId"`
	MatchingSignals []Signal  `json:"matchingSignals"`
	Score           int       `json:"score"`
}

// FindLinkedAccounts returns the accounts, other than the current one, that
// share at least one non-supporting signal with the current observation.
// Signals are aggregated per account, so repeated observations never add
// strength. Only direct matches are considered; ExploreLinkedAccounts adds
// the indirect ones. The result is sorted by account ID and never nil.
func FindLinkedAccounts(current models.Observation, history []models.Observation) []LinkedAccount {
	matched := map[uuid.UUID]map[Signal]bool{}

	for _, past := range history {
		if past.AccountID == current.AccountID {
			continue
		}
		for _, m := range matchers {
			if !m.match(current, past) {
				continue
			}
			if matched[past.AccountID] == nil {
				matched[past.AccountID] = map[Signal]bool{}
			}
			matched[past.AccountID][m.signal] = true
		}
	}

	linked := []LinkedAccount{}
	for id, signals := range matched {
		account := LinkedAccount{
			AccountID:       id,
			CorrelationType: CorrelationDirect,
			Depth:           1,
			MatchingSignals: []Signal{},
			Path:            []uuid.UUID{current.AccountID, id},
		}
		linking := false
		for _, m := range matchers {
			if signals[m.signal] {
				account.MatchingSignals = append(account.MatchingSignals, m.signal)
				linking = linking || !m.supporting
			}
		}
		if linking {
			linked = append(linked, account)
		}
	}

	sort.Slice(linked, func(i, j int) bool {
		return linked[i].AccountID.String() < linked[j].AccountID.String()
	})

	return linked
}

// LinkedAccountIDs returns the IDs of the linked accounts, in the same order.
func LinkedAccountIDs(linked []LinkedAccount) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(linked))
	for _, account := range linked {
		ids = append(ids, account.AccountID)
	}
	return ids
}

// sameFingerprint reports whether two observations have the same visitor ID
// from compatible FingerprintJS versions. FingerprintJS only "tries" to keep
// visitor IDs stable within a minor version, and may change them in any
// release, so versions are compatible only when both are known and equal.
// Retrieval (observationDAO.GetMatchingObservations) applies the same rule.
func sameFingerprint(a, b models.Observation) bool {
	return same(a.FingerprintID, b.FingerprintID) && same(a.FingerprintVersion, b.FingerprintVersion)
}

// same reports whether both values are present, non-zero and equal.
// Missing values are never evidence of a link.
func same[T comparable](a, b *T) bool {
	var zero T
	return a != nil && b != nil && *a != zero && *a == *b
}

// orderedSignals lists the matching signals in their fixed order.
func orderedSignals(device, local bool) []Signal {
	signals := []Signal{}
	if device {
		signals = append(signals, SignalDeviceCookieID)
	}
	if local {
		signals = append(signals, SignalLocalStorageID)
	}
	return signals
}
