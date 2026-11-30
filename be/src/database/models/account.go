package models

import (
	"time"

	"github.com/google/uuid"
)

// Model that represents the account of an user
type Account struct {
	ID              uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	FirstName       string     `json:"firstName"`
	MiddleNames     string     `json:"middleNames"`
	LastName        string     `json:"lastName"`
	Email           string     `json:"email"`
	PhoneNumber     *string    `json:"phoneNumber"`
	PasswordHash    string     `json:"-"`
	Role            string     `gorm:"default:customer" json:"role"`
	Status          string     `gorm:"default:active" json:"status"`
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt"`
	CreatedAt       time.Time  `json:"createdAt"`
}
