package models

import (
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/datatypes"
)

type GameRound struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	UserID       uint           `gorm:"index;not null" json:"user_id"`
	BetAmount    decimal.Decimal `gorm:"type:numeric(18,2);not null" json:"bet_amount"`
	WinAmount    decimal.Decimal `gorm:"type:numeric(18,2);not null" json:"win_amount"`
	GridResult   datatypes.JSON `gorm:"type:jsonb" json:"grid_result"`
	PaylinesHit  datatypes.JSON `gorm:"type:jsonb" json:"paylines_hit"`
	CreatedAt    time.Time      `json:"created_at"`
}
