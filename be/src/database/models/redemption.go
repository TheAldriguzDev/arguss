package models

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Redemption records a promotion redemption attempt and its risk assessment.
type Redemption struct {
	// Identifier of the redemption trial
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	AccountID   uuid.UUID  `gorm:"type:uuid;not null;index:redemptions_account_id_idx;uniqueIndex:redemptions_single_approval_idx,priority:1,where:status = 'approved'" json:"accountId"`
	Account     *Account   `gorm:"foreignKey:AccountID" json:"-"`
	PromotionID uuid.UUID  `gorm:"type:uuid;not null;index:redemptions_promotion_id_idx;uniqueIndex:redemptions_single_approval_idx,priority:2" json:"promotionId"`
	Promotion   *Promotion `gorm:"foreignKey:PromotionID" json:"-"`
	// Reference to the signals collected within the specific-redemption trial
	ObservationID uuid.UUID    `gorm:"type:uuid;not null;unique" json:"observationId"`
	Observation   *Observation `gorm:"foreignKey:ObservationID" json:"-"`
	// Risk associated with the redemption
	RiskScore int `gorm:"type:integer;not null;check:redemptions_risk_score_check,risk_score BETWEEN 0 AND 100" json:"riskScore"`
	// Eventual reasons associated with the redemption trial
	Reasons                 json.RawMessage `gorm:"type:jsonb;serializer:json;not null;default:'[]'::jsonb" json:"reasons"`
	PotentialLinkedAccounts json.RawMessage `gorm:"type:jsonb;serializer:json;not null;default:'[]'::jsonb" json:"potentialLinkedAccounts"`
	// Status of the redemption -> may be in quarantine
	Status    string    `gorm:"type:text;not null;check:redemptions_status_check,status IN ('approved', 'pending_review', 'denied')" json:"status"`
	CreatedAt time.Time `gorm:"type:timestamptz;not null;default:now()" json:"createdAt"`
}
