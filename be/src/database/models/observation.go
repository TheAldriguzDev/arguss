package models

import (
	"time"

	"github.com/google/uuid"
)

// Model that represents observations of the activity done by the users.
// It is used to correlate activity of the same user across multiple accounts to
// detect a potential abuse.
type Observation struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	AccountID      uuid.UUID  `gorm:"type:uuid;not null;index:observations_account_id_idx" json:"accountId"`
	Account        *Account   `gorm:"foreignKey:AccountID;constraint:OnDelete:CASCADE" json:"-"`
	EventType      string     `gorm:"type:text;not null;check:observations_event_type_check,event_type IN ('signup', 'login', 'redeem')" json:"eventType"`
	DeviceCookieID *uuid.UUID `gorm:"type:uuid;index:observations_device_cookie_id_idx" json:"deviceCookieId"`
	LocalStorageID *uuid.UUID `gorm:"type:uuid;index:observations_local_storage_id_idx" json:"localStorageId"`
	CreatedAt      time.Time  `gorm:"type:timestamptz;not null;default:now()" json:"createdAt"`
}
