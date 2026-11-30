package observationDAO

import (
	"argus_be/src/database/models"

	"gorm.io/gorm"
)

func CreateObservation(tx *gorm.DB, observation *models.Observation) error {
	return tx.Create(observation).Error
}
