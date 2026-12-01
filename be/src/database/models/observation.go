package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Model that represents observations of the activity done by the users.
// It is used to correlate activity of the same user across multiple accounts to
// detect a potential abuse. Missing signals are stored as NULL.
type Observation struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	AccountID      uuid.UUID  `gorm:"type:uuid;not null;index:observations_account_id_idx" json:"accountId"`
	Account        *Account   `gorm:"foreignKey:AccountID;constraint:OnDelete:CASCADE" json:"-"`
	EventType      string     `gorm:"type:text;not null;check:observations_event_type_check,event_type IN ('signup', 'login', 'redeem')" json:"eventType"`
	DeviceCookieID *uuid.UUID `gorm:"type:uuid;index:observations_device_cookie_id_idx" json:"deviceCookieId"`
	LocalStorageID *uuid.UUID `gorm:"type:uuid;index:observations_local_storage_id_idx" json:"localStorageId"`
	// FingerprintJS: visitor ID, library version and the selected components.
	FingerprintID         *string                    `gorm:"type:text;index:observations_fingerprint_id_idx" json:"fingerprintId"`
	FingerprintVersion    *string                    `gorm:"type:text" json:"fingerprintVersion"`
	FingerprintComponents map[string]json.RawMessage `gorm:"type:jsonb;serializer:json" json:"fingerprintComponents"`
	// Hash of the device-level components, which survive a change of browser.
	DeviceHash *string `gorm:"type:text;index:observations_device_hash_idx" json:"deviceHash"`
	// Network signals, read by the backend from the request.
	IPAddress      *string `gorm:"type:text" json:"ipAddress"`
	UserAgent      *string `gorm:"type:text" json:"userAgent"`
	AcceptLanguage *string `gorm:"type:text" json:"acceptLanguage"`
	// Shipping address of a redemption, as submitted and normalized.
	Address           *Address  `gorm:"type:jsonb;serializer:json" json:"address"`
	NormalizedAddress *Address  `gorm:"type:jsonb;serializer:json" json:"normalizedAddress"`
	CreatedAt         time.Time `gorm:"type:timestamptz;not null;default:now()" json:"createdAt"`
}

// Address is a postal address.
type Address struct {
	Street     string `json:"street"`
	Number     string `json:"number"`
	PostalCode string `json:"postalCode"`
	City       string `json:"city"`
	Country    string `json:"country"`
}
