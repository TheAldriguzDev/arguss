package models

import (
	"time"

	"github.com/google/uuid"
)

// Model that represent active promotions that users can redeem.
// We assume that a promotion can be used only one time per account.
type Promotion struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Code        string    `gorm:"type:text;not null;unique" json:"code"`
	Description string    `gorm:"type:text;not null;default:''" json:"description"`
	Active      *bool     `gorm:"not null;default:true" json:"active"`
	CreatedAt   time.Time `gorm:"type:timestamptz;not null;default:now()" json:"createdAt"`
}
