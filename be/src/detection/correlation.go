package detection

import (
	"sort"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Signal names a browser identifier shared by two accounts.
type Signal string

// Browser matching signals, always reported in this order (email signals,
// in email.go, follow them).
const (
	SignalDeviceCookieID Signal = "device_cookie_id"
	SignalLocalStorageID Signal = "local_storage_id"
)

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
// CorrelationScore (strongest applicable evidence), PreviousRedemptionStatus,
// StatusWeight and RiskContribution are set by AssessRedemption: the
// correlation is kept separate from the promotion abuse risk it adds.
type LinkedAccount struct {
	AccountID                uuid.UUID       `json:"accountId"`
	CorrelationType          CorrelationType `json:"correlationType"`
	Depth                    int             `json:"depth"`
	MatchingSignals          []Signal        `json:"matchingSignals"`
	Path                     []uuid.UUID     `json:"path"`
	PathEvidence             []PathStep      `json:"pathEvidence,omitempty"`
	PathScore                int             `json:"pathScore,omitempty"`
	EmailEvidence            *EmailEvidence  `json:"emailEvidence,omitempty"`
	CorrelationScore         int             `json:"correlationScore,omitempty"`
	PreviousRedemptionStatus string          `json:"previousRedemptionStatus,omitempty"`
	StatusWeight             float64         `json:"statusWeight"`
	RiskContribution         int             `json:"riskContribution"`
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
// share at least one browser identifier with the current observation.
// Signals are aggregated per account, so repeated observations never add
// strength. Only direct matches are considered; ExploreLinkedAccounts adds
// the indirect ones. The result is sorted by account ID and never nil.
func FindLinkedAccounts(current models.Observation, history []models.Observation) []LinkedAccount {
	device := map[uuid.UUID]bool{}
	local := map[uuid.UUID]bool{}

	for _, past := range history {
		if past.AccountID == current.AccountID {
			continue
		}
		if sameID(current.DeviceCookieID, past.DeviceCookieID) {
			device[past.AccountID] = true
		}
		if sameID(current.LocalStorageID, past.LocalStorageID) {
			local[past.AccountID] = true
		}
	}

	return linkedAccounts(current.AccountID, device, local)
}

// LinkedAccountIDs returns the IDs of the linked accounts, in the same order.
func LinkedAccountIDs(linked []LinkedAccount) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(linked))
	for _, account := range linked {
		ids = append(ids, account.AccountID)
	}
	return ids
}

// sameID reports whether both identifiers are present, non-nil and equal.
// Missing identifiers are never evidence of a link.
func sameID(a, b *uuid.UUID) bool {
	return a != nil && b != nil && *a != uuid.Nil && *a == *b
}

// linkedAccounts merges the per-signal matches into one direct entry per
// account, sorted by account ID.
func linkedAccounts(currentID uuid.UUID, device, local map[uuid.UUID]bool) []LinkedAccount {
	ids := map[uuid.UUID]bool{}
	for id := range device {
		ids[id] = true
	}
	for id := range local {
		ids[id] = true
	}

	linked := make([]LinkedAccount, 0, len(ids))
	for id := range ids {
		linked = append(linked, LinkedAccount{
			AccountID:       id,
			CorrelationType: CorrelationDirect,
			Depth:           1,
			MatchingSignals: orderedSignals(device[id], local[id]),
			Path:            []uuid.UUID{currentID, id},
		})
	}

	sort.Slice(linked, func(i, j int) bool {
		return linked[i].AccountID.String() < linked[j].AccountID.String()
	})

	return linked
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
