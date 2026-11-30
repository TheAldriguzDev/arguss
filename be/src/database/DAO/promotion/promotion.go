package promotionDAO

import (
	"argus_be/src/database/models"

	"gorm.io/gorm"
)

// GetActivePromotions returns every promotion that can currently be redeemed.
func GetActivePromotions(tx *gorm.DB) ([]models.Promotion, error) {
	promotions := []models.Promotion{}

	err := tx.Where("active = ?", true).Order("created_at").Find(&promotions).Error
	if err != nil {
		return nil, err
	}

	return promotions, nil
}

// GetPromotionByCode returns the promotion with the given code.
// A missing promotion returns gorm.ErrRecordNotFound.
func GetPromotionByCode(tx *gorm.DB, code string) (*models.Promotion, error) {
	var promotion models.Promotion

	if err := tx.Where("code = ?", code).First(&promotion).Error; err != nil {
		return nil, err
	}

	return &promotion, nil
}
