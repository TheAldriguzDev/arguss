package models

import (
	"database/sql/driver"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// AccountEmailFeature stores reputation and normalization features for an account's email.
type AccountEmailFeature struct {
	AccountID        uuid.UUID `gorm:"type:uuid;primaryKey" json:"accountId"`
	Account          *Account  `gorm:"foreignKey:AccountID;constraint:OnDelete:CASCADE" json:"-"`
	IsDisposable     bool      `gorm:"not null;default:false" json:"isDisposable"`
	CanonicalEmail   string    `gorm:"type:text;not null" json:"canonicalEmail"`
	Domain           string    `gorm:"type:text;not null" json:"domain"`
	Handle           string    `gorm:"type:text;not null" json:"handle"`
	NormalizedHandle *string   `gorm:"type:text" json:"normalizedHandle"`
	AlphabeticStem   *string   `gorm:"type:text" json:"alphabeticStem"`
	AlphabeticTokens TextArray `gorm:"type:text[];not null;default:'{}'" json:"alphabeticTokens"`
	NumericTokens    TextArray `gorm:"type:text[];not null;default:'{}'" json:"numericTokens"`
	TokenKey         *string   `gorm:"type:text" json:"tokenKey"`
	CreatedAt        time.Time `gorm:"type:timestamptz;not null;default:now()" json:"createdAt"`
	UpdatedAt        time.Time `gorm:"type:timestamptz;not null;default:now()" json:"updatedAt"`
}

// TextArray maps a slice of strings to a PostgreSQL text array through database/sql.
type TextArray []string

// Scan decodes a PostgreSQL text array (NULL becomes nil).
func (a *TextArray) Scan(src any) error {
	return pgtype.NewMap().SQLScanner((*[]string)(a)).Scan(src)
}

// Value encodes the slice as a PostgreSQL text array literal. A nil slice is
// stored as an empty array, since both columns are NOT NULL.
func (a TextArray) Value() (driver.Value, error) {
	if a == nil {
		a = TextArray{}
	}
	encoded, err := pgtype.NewMap().Encode(pgtype.TextArrayOID, pgtype.TextFormatCode, []string(a), nil)
	if err != nil || encoded == nil {
		return nil, err
	}
	return string(encoded), nil
}
