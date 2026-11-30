package detection

import (
	"sort"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Signal names a browser identifier shared by two accounts.
type Signal string

// Matching signals, always reported in this order.
const (
	SignalDeviceCookieID Signal = "device_cookie_id"
	SignalLocalStorageID Signal = "local_storage_id"
)

// LinkedAccount is an account potentially operated by the same person as the
// current one, with the identifiers that link them.
type LinkedAccount struct {
	AccountID       uuid.UUID `json:"accountId"`
	MatchingSignals []Signal  `json:"matchingSignals"`
}

// FindLinkedAccounts returns the accounts, other than the current one, that
// share at least one browser identifier with the current observation.
// Signals are aggregated per account, so repeated observations never add
// strength. Only direct matches are considered (no transitive links).
// The result is sorted by account ID and never nil.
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

	return linkedAccounts(device, local)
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

// linkedAccounts merges the per-signal matches into one entry per account,
// sorted by account ID.
func linkedAccounts(device, local map[uuid.UUID]bool) []LinkedAccount {
	ids := map[uuid.UUID]bool{}
	for id := range device {
		ids[id] = true
	}
	for id := range local {
		ids[id] = true
	}

	linked := make([]LinkedAccount, 0, len(ids))
	for id := range ids {
		signals := []Signal{}
		if device[id] {
			signals = append(signals, SignalDeviceCookieID)
		}
		if local[id] {
			signals = append(signals, SignalLocalStorageID)
		}
		linked = append(linked, LinkedAccount{AccountID: id, MatchingSignals: signals})
	}

	sort.Slice(linked, func(i, j int) bool {
		return linked[i].AccountID.String() < linked[j].AccountID.String()
	})

	return linked
}
