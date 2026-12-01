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

// GetRedemptionStatusesByAccounts returns one row per distinct account and
// status among the redemptions of the promotion attempted by the given
// accounts (approved, pending_review or denied), ordered by account ID and
// status. Only AccountID, PromotionID and Status are set: repeated attempts
// collapse into one row, so they can never add weight. Batch query: one query
// for every linked account. An empty account list returns an empty slice
// without querying the database.
func GetRedemptionStatusesByAccounts(tx *gorm.DB, accountIDs []uuid.UUID, promotionID uuid.UUID) ([]models.Redemption, error) {
	redemptions := []models.Redemption{}

	if len(accountIDs) == 0 {
		return redemptions, nil
	}

	err := tx.Model(&models.Redemption{}).
		Distinct("account_id", "promotion_id", "status").
		Where("account_id IN ? AND promotion_id = ?", accountIDs, promotionID).
		Order("account_id, status").
		Find(&redemptions).Error
	if err != nil {
		return nil, err
	}

	return redemptions, nil
}
