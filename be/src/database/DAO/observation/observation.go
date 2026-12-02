package observationDAO

import (
	"argus_be/src/database/models"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func CreateObservation(tx *gorm.DB, observation *models.Observation) error {
	return tx.Create(observation).Error
}

// GetObservationsByAccountID returns the observations recorded for an account,
// oldest first.
func GetObservationsByAccountID(tx *gorm.DB, accountID uuid.UUID) ([]models.Observation, error) {
	observations := []models.Observation{}

	err := tx.Where("account_id = ?", accountID).Order("created_at").Find(&observations).Error
	if err != nil {
		return nil, err
	}

	return observations, nil
}

// Tiers of GetMatchingObservations, in priority order: persistent browser
// identifiers, then the fingerprint (visitor ID or device hash), then the
// shipping address postal code.
const (
	TierIdentifiers = "identifiers"
	TierFingerprint = "fingerprint"
	TierAddress     = "address"
)

// MatchLimits are the row limits of GetMatchingObservations, one per tier, so
// many weak matches can never crowd out the persistent identifier matches.
type MatchLimits struct {
	Identifiers int `json:"identifiers"`
	Fingerprint int `json:"fingerprint"`
	Address     int `json:"address"`
}

// GetMatchingObservations returns the observations (of any event type) that
// share a linking signal with o: a browser identifier, the visitor ID from the
// same FingerprintJS version (detection.sameFingerprint applies the same
// rule), the device hash or the country and postal code of a complete shipping
// address. Supporting signals (IP address, HTTP headers) are not searched:
// they only strengthen the accounts found here.
//
// Each observation belongs to its first matching tier, and each tier keeps its
// newest observations up to its limit (ties broken by ID, so the result is
// deterministic). The tiers whose limit was reached are returned in priority
// order: their older matches were not retrieved, so the result is not
// exhaustive. Missing signals are ignored; when all are missing no query is
// executed and an empty slice is returned. One query is run.
func GetMatchingObservations(tx *gorm.DB, o models.Observation, limits MatchLimits) ([]models.Observation, []string, error) {
	observations := []models.Observation{}
	tiers := matchTiers(o, limits)

	var parts []string
	var args []any
	var previous []condition
	for i, t := range tiers {
		if len(t.where.parts) == 0 {
			continue
		}
		where, whereArgs := t.where.sql(), slices.Clone(t.where.args)
		for _, p := range previous {
			where += " AND " + p.sql() + " IS NOT TRUE"
			whereArgs = append(whereArgs, p.args...)
		}
		parts = append(parts, fmt.Sprintf("(SELECT *, %d AS tier FROM observations WHERE %s ORDER BY created_at DESC, id LIMIT %d)", i, where, t.limit+1))
		args = append(args, whereArgs...)
		previous = append(previous, t.where)
	}
	if len(parts) == 0 {
		return observations, []string{}, nil
	}

	var rows []matchRow
	query := "SELECT * FROM (" + strings.Join(parts, " UNION ALL ") + ") AS matches ORDER BY tier, created_at DESC, id"
	if err := tx.Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, nil, err
	}

	// Each tier fetched one extra row: its presence means the limit was reached.
	counts := make([]int, len(tiers))
	truncated := []string{}
	for _, row := range rows {
		counts[row.Tier]++
		if counts[row.Tier] <= tiers[row.Tier].limit {
			observations = append(observations, row.Observation)
		} else if counts[row.Tier] == tiers[row.Tier].limit+1 {
			truncated = append(truncated, tiers[row.Tier].name)
		}
	}
	return observations, truncated, nil
}

// matchRow is an observation with the tier that retrieved it.
type matchRow struct {
	models.Observation `gorm:"embedded"`
	Tier               int
}

// matchTier is one tier of GetMatchingObservations.
type matchTier struct {
	name  string
	where condition
	limit int
}

// matchTiers builds the conditions of the signals present in o, by tier.
func matchTiers(o models.Observation, limits MatchLimits) []matchTier {
	var identifiers, fingerprint, address condition
	if o.DeviceCookieID != nil && *o.DeviceCookieID != uuid.Nil {
		identifiers.or("device_cookie_id = ?", *o.DeviceCookieID)
	}
	if o.LocalStorageID != nil && *o.LocalStorageID != uuid.Nil {
		identifiers.or("local_storage_id = ?", *o.LocalStorageID)
	}
	if o.FingerprintID != nil && o.FingerprintVersion != nil {
		fingerprint.or("fingerprint_id = ? AND fingerprint_version = ?", *o.FingerprintID, *o.FingerprintVersion)
	}
	if o.DeviceHash != nil {
		fingerprint.or("device_hash = ?", *o.DeviceHash)
	}
	if a := o.NormalizedAddress; a != nil && a.Country != "" && a.PostalCode != "" {
		address.or("normalized_address->>'country' = ? AND normalized_address->>'postalCode' = ?", a.Country, a.PostalCode)
	}
	return []matchTier{
		{TierIdentifiers, identifiers, limits.Identifiers},
		{TierFingerprint, fingerprint, limits.Fingerprint},
		{TierAddress, address, limits.Address},
	}
}

// condition is a disjunction of SQL predicates with their arguments.
type condition struct {
	parts []string
	args  []any
}

// or adds a predicate to the disjunction.
func (c *condition) or(predicate string, args ...any) {
	c.parts = append(c.parts, predicate)
	c.args = append(c.args, args...)
}

// sql returns the disjunction, each predicate and the whole disjunction in
// parentheses, so it can be combined with AND safely.
func (c condition) sql() string {
	return "((" + strings.Join(c.parts, ") OR (") + "))"
}

// GetObservationsByAccountIDs returns the newest observations recorded for
// any of the given accounts, up to limit, and whether the limit was reached
// (older observations were then not retrieved). Batch version of
// GetObservationsByAccountID for the graph exploration: one query for a whole
// level of accounts. An empty account list returns an empty slice without
// querying the database.
func GetObservationsByAccountIDs(tx *gorm.DB, accountIDs []uuid.UUID, limit int) ([]models.Observation, bool, error) {
	if len(accountIDs) == 0 {
		return []models.Observation{}, false, nil
	}

	return newest(tx.Where("account_id IN ?", accountIDs), limit)
}

// GetObservationsByIdentifiers returns the newest observations (of any event
// type) whose device cookie ID is one of deviceCookieIDs OR whose local
// storage ID is one of localStorageIDs, up to limit, and whether the limit was
// reached. Batch version of GetMatchingObservations. Nil identifiers are
// ignored, so they never count as a match; when none is left no query is
// executed and an empty slice is returned.
func GetObservationsByIdentifiers(tx *gorm.DB, deviceCookieIDs []uuid.UUID, localStorageIDs []uuid.UUID, limit int) ([]models.Observation, bool, error) {
	var conditions []string
	var args []any

	if devices := withoutNil(deviceCookieIDs); len(devices) > 0 {
		conditions = append(conditions, "device_cookie_id IN ?")
		args = append(args, devices)
	}

	if locals := withoutNil(localStorageIDs); len(locals) > 0 {
		conditions = append(conditions, "local_storage_id IN ?")
		args = append(args, locals)
	}

	if len(conditions) == 0 {
		return []models.Observation{}, false, nil
	}

	return newest(tx.Where(strings.Join(conditions, " OR "), args...), limit)
}

// newest runs the query for its newest observations (ties broken by ID), up to
// limit. It fetches one extra row to tell whether the limit was reached.
func newest(query *gorm.DB, limit int) ([]models.Observation, bool, error) {
	observations := []models.Observation{}
	if err := query.Order("created_at DESC, id").Limit(limit + 1).Find(&observations).Error; err != nil {
		return nil, false, err
	}
	if len(observations) > limit {
		return observations[:limit], true, nil
	}
	return observations, false, nil
}

// withoutNil drops nil UUIDs, which never identify a browser.
func withoutNil(ids []uuid.UUID) []uuid.UUID {
	kept := []uuid.UUID{}
	for _, id := range ids {
		if id != uuid.Nil {
			kept = append(kept, id)
		}
	}
	return kept
}
