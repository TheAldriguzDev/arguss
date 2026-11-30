package accountDAO

import (
	"argus_be/src/database/models"

	"github.com/google/uuid"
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

// GetAccountsByIDs returns the accounts with the given IDs. Unknown IDs are
// skipped. An empty list returns an empty slice without querying the database.
func GetAccountsByIDs(tx *gorm.DB, ids []uuid.UUID) ([]models.Account, error) {
	accounts := []models.Account{}

	if len(ids) == 0 {
		return accounts, nil
	}

	if err := tx.Where("id IN ?", ids).Find(&accounts).Error; err != nil {
		return nil, err
	}

	return accounts, nil
}
