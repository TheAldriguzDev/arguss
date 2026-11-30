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

// GetMatchingObservations returns the observations (of any event type) whose
// device cookie ID OR local storage ID matches the given identifiers.
// Nil identifiers are ignored, so they never count as a match; when both are
// nil no query is executed and an empty slice is returned.
func GetMatchingObservations(tx *gorm.DB, deviceCookieID uuid.UUID, localStorageID uuid.UUID) ([]models.Observation, error) {
	observations := []models.Observation{}

	var conditions []string
	var args []any

	if deviceCookieID != uuid.Nil {
		conditions = append(conditions, "device_cookie_id = ?")
		args = append(args, deviceCookieID)
	}

	if localStorageID != uuid.Nil {
		conditions = append(conditions, "local_storage_id = ?")
		args = append(args, localStorageID)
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
