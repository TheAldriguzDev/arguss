package accountDAO

import (
	"argus_be/src/database/models"

	"gorm.io/gorm"
)

func CreateAccount(tx *gorm.DB, account *models.Account) error {
	return tx.Create(account).Error
}

func GetAccountByEmail(tx *gorm.DB, email string) (*models.Account, error) {
	var account models.Account

	if err := tx.Where("email = ?", email).First(&account).Error; err != nil {
		return nil, err
	}

	return &account, nil
}
