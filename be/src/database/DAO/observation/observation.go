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
