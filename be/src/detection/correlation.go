package detection

import (
	"sort"

	"argus_be/src/database/models"

	"github.com/google/uuid"
)

// Signal names a signal shared by two accounts.
type Signal string

// Matching signals, always reported in this order.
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
	{SignalFingerprintID, false, func(a, b models.Observation) bool { return same(a.FingerprintID, b.FingerprintID) }},
	{SignalDeviceHash, false, func(a, b models.Observation) bool { return same(a.DeviceHash, b.DeviceHash) }},
	{SignalShippingAddress, false, func(a, b models.Observation) bool { return sameAddress(a.NormalizedAddress, b.NormalizedAddress) }},
	{SignalIPAddress, true, func(a, b models.Observation) bool { return same(a.IPAddress, b.IPAddress) }},
	{SignalHTTPHeaders, true, func(a, b models.Observation) bool {
		return same(a.UserAgent, b.UserAgent) && same(a.AcceptLanguage, b.AcceptLanguage)
	}},
}

// LinkedAccount is an account potentially operated by the same person as the
// current one, with the signals that link them.
type LinkedAccount struct {
	AccountID       uuid.UUID `json:"accountId"`
	MatchingSignals []Signal  `json:"matchingSignals"`
}

// FindLinkedAccounts returns the accounts, other than the current one, that
// share at least one non-supporting signal with the current observation.
// Signals are aggregated per account, so repeated observations never add
// strength. Only direct matches are considered (no transitive links).
// The result is sorted by account ID and never nil.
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
		account := LinkedAccount{AccountID: id, MatchingSignals: []Signal{}}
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

// same reports whether both values are present, non-zero and equal.
// Missing values are never evidence of a link.
func same[T comparable](a, b *T) bool {
	var zero T
	return a != nil && b != nil && *a != zero && *a == *b
}
