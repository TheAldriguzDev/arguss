package observationDAO

import (
	"argus_be/src/database/models"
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

// GetMatchingObservations returns the observations (of any event type) that
// share a linking signal with o: a browser identifier, the fingerprint, the
// device hash or the postal code of the shipping address. Supporting signals
// (IP address, HTTP headers) are not searched: they only strengthen the
// accounts found here. Missing signals are ignored; when all are missing no
// query is executed and an empty slice is returned.
func GetMatchingObservations(tx *gorm.DB, o models.Observation) ([]models.Observation, error) {
	observations := []models.Observation{}

	var conditions []string
	var args []any
	add := func(condition string, values ...any) {
		conditions = append(conditions, condition)
		args = append(args, values...)
	}

	if o.DeviceCookieID != nil && *o.DeviceCookieID != uuid.Nil {
		add("device_cookie_id = ?", *o.DeviceCookieID)
	}
	if o.LocalStorageID != nil && *o.LocalStorageID != uuid.Nil {
		add("local_storage_id = ?", *o.LocalStorageID)
	}
	if o.FingerprintID != nil {
		add("fingerprint_id = ?", *o.FingerprintID)
	}
	if o.DeviceHash != nil {
		add("device_hash = ?", *o.DeviceHash)
	}
	if a := o.NormalizedAddress; a != nil && a.PostalCode != "" {
		add("normalized_address->>'country' = ? AND normalized_address->>'postalCode' = ?", a.Country, a.PostalCode)
	}

	if len(conditions) == 0 {
		return observations, nil
	}

	where := "(" + strings.Join(conditions, ") OR (") + ")"
	err := tx.Where(where, args...).Order("created_at").Find(&observations).Error
	if err != nil {
		return nil, err
	}

	return observations, nil
}

// GetObservationsByAccountIDs returns the observations recorded for any of
// the given accounts, oldest first. Batch version of GetObservationsByAccountID
// for the graph exploration: one query for a whole level of accounts.
// An empty account list returns an empty slice without querying the database.
func GetObservationsByAccountIDs(tx *gorm.DB, accountIDs []uuid.UUID) ([]models.Observation, error) {
	observations := []models.Observation{}

	if len(accountIDs) == 0 {
		return observations, nil
	}

	err := tx.Where("account_id IN ?", accountIDs).Order("created_at").Find(&observations).Error
	if err != nil {
		return nil, err
	}

	return observations, nil
}

// GetObservationsByIdentifiers returns the observations (of any event type)
// whose device cookie ID is one of deviceCookieIDs OR whose local storage ID
// is one of localStorageIDs. Batch version of GetMatchingObservations.
// Nil identifiers are ignored, so they never count as a match; when none is
// left no query is executed and an empty slice is returned.
func GetObservationsByIdentifiers(tx *gorm.DB, deviceCookieIDs []uuid.UUID, localStorageIDs []uuid.UUID) ([]models.Observation, error) {
	observations := []models.Observation{}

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
		return observations, nil
	}

	err := tx.Where(strings.Join(conditions, " OR "), args...).Order("created_at").Find(&observations).Error
	if err != nil {
		return nil, err
	}

	return observations, nil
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
