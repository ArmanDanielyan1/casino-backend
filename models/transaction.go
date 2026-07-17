package models

import (
	"time"

	"github.com/shopspring/decimal"
)

type Transaction struct {
	ID             uint            `gorm:"primaryKey" json:"id"`
	UserID         uint            `gorm:"index;not null" json:"user_id"`
	Type           string          `gorm:"size:20;not null" json:"type"`
	Amount         decimal.Decimal `gorm:"type:numeric(18,2);not null" json:"amount"`
	BalanceAfter   decimal.Decimal `gorm:"type:numeric(18,2);not null" json:"balance_after"`
	Status         string          `gorm:"size:30;not null" json:"status"`
	StripeReference *string         `gorm:"size:255" json:"stripe_reference,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}
