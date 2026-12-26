package model

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/money"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// A request may have several WS rounds and a round may increase its reservation.
// A retry of a rolled-back operation reuses the same round and sequence number.
type BillingOperation struct {
	RoundID        string `gorm:"primaryKey;size:36"`
	Step           int    `gorm:"primaryKey;autoIncrement:false"`
	RequestID      string `gorm:"size:191;index"`
	Kind           string `gorm:"size:16"`
	UserID         int    `gorm:"index:idx_billing_user_time"`
	TokenID        int
	SubscriptionID int
	Amount         money.USD
	DividendAmount money.USD
	CreatedAt      int64 `gorm:"index:idx_billing_user_time"`
}

func (c *RelayCharge) ensureRound() {
	if c.RoundID == "" {
		c.RoundID = uuid.NewString()
	}
}

func (c *RelayCharge) record(tx *gorm.DB, kind string, amount, dividend money.USD, subscription int) error {
	return tx.Create(&BillingOperation{RoundID: c.RoundID, Step: c.step, RequestID: c.RequestID, Kind: kind, UserID: c.UserID, TokenID: c.TokenID, SubscriptionID: subscription, Amount: amount, DividendAmount: dividend}).Error
}

func appendUsage(tx *gorm.DB, sample QuotaData) error {
	sample.CreatedAt -= sample.CreatedAt % 3600
	data, err := common.Marshal(sample)
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return tx.Create(&UsageJournal{ID: id.String(), Payload: string(data)}).Error
}
