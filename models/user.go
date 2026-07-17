package models

import (
	"time"

	"github.com/shopspring/decimal"
)

type User struct {
	ID            uint              `gorm:"primaryKey" json:"id"`
	Email         string            `gorm:"uniqueIndex;size:255;not null" json:"email"`
	Username      string            `gorm:"uniqueIndex;size:100;not null" json:"username"`
	PasswordHash  string            `gorm:"not null" json:"-"`
	FullName      string            `json:"full_name"`
	DateOfBirth   *time.Time        `gorm:"type:date" json:"date_of_birth"`
	Country       string            `json:"country"`
	Currency      string            `json:"currency"`
	AvatarURL     string            `json:"avatar_url"`
	Balance       decimal.Decimal   `gorm:"type:numeric(18,2);not null;default:0" json:"balance"`
	BonusBalance  decimal.Decimal   `gorm:"type:numeric(18,2);not null;default:0" json:"bonus_balance"`
	AccountStatus string            `gorm:"size:50;default:'active'" json:"account_status"`
	IsVerified    bool              `gorm:"default:true" json:"is_verified"`
	DepositLimit  *decimal.Decimal  `gorm:"type:numeric(18,2)" json:"deposit_limit"`
	SelfExcluded  bool              `gorm:"default:false" json:"self_excluded"`
	CreatedAt     time.Time         `json:"created_at"`
	LastLoginAt   *time.Time        `json:"last_login_at"`
	Transactions  []Transaction     `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE" json:"transactions,omitempty"`
	GameRounds    []GameRound       `gorm:"foreignKey:UserID;constraint:OnDelete:CASCADE" json:"game_rounds,omitempty"`
}
