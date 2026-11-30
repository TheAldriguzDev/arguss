package redemptionDAO

import (
	"argus_be/src/database/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Status of a redemption that granted the promotion.
const approvedStatus = "approved"

// CreateRedemption stores a redemption attempt and its risk assessment.
func CreateRedemption(tx *gorm.DB, redemption *models.Redemption) error {
	return tx.Create(redemption).Error
}

// HasApprovedRedemption reports whether the account already obtained
// an approved redemption of the promotion.
func HasApprovedRedemption(tx *gorm.DB, accountID uuid.UUID, promotionID uuid.UUID) (bool, error) {
	var count int64

	err := tx.Model(&models.Redemption{}).
		Where("account_id = ? AND promotion_id = ? AND status = ?", accountID, promotionID, approvedStatus).
		Count(&count).Error
	if err != nil {
		return false, err
	}

	return count > 0, nil
}

// GetApprovedRedemptionsByAccounts returns the approved redemptions of the
// promotion obtained by any of the given accounts.
// An empty account list returns an empty slice without querying the database.
func GetApprovedRedemptionsByAccounts(tx *gorm.DB, accountIDs []uuid.UUID, promotionID uuid.UUID) ([]models.Redemption, error) {
	redemptions := []models.Redemption{}

	if len(accountIDs) == 0 {
		return redemptions, nil
	}

	err := tx.Where("account_id IN ? AND promotion_id = ? AND status = ?", accountIDs, promotionID, approvedStatus).
		Order("created_at").
		Find(&redemptions).Error
	if err != nil {
		return nil, err
	}

	return redemptions, nil
}
