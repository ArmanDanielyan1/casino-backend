// Command seed inserts a demo account so a fresh database is immediately
// playable, without having to register through the UI. It is idempotent: if the
// demo user already exists it does nothing, so it is safe to run on every
// startup. ConnectDatabase runs AutoMigrate, so this also works against a brand
// new database with no tables yet.
//
//	go run ./cmd/seed         # locally, against the .env database
//	docker compose run --rm seed
package main

import (
	"log"
	"time"

	"casino-backend/config"
	"casino-backend/models"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
)

const (
	demoEmail    = "demo@crown.test"
	demoUsername = "demoplayer"
	demoPassword = "demo12345"
	demoBalance  = 1000
)

func main() {
	if _, err := config.ConnectDatabase(); err != nil {
		log.Fatalf("seed: database connection failed: %v", err)
	}

	var existing models.User
	if err := config.DB.Where("email = ?", demoEmail).First(&existing).Error; err == nil {
		log.Printf("seed: demo user %s already exists (id %d) — nothing to do", demoEmail, existing.ID)
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(demoPassword), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("seed: could not hash password: %v", err)
	}

	dob := time.Date(1995, 4, 12, 0, 0, 0, 0, time.UTC)
	user := models.User{
		Email:         demoEmail,
		Username:      demoUsername,
		PasswordHash:  string(hash),
		DateOfBirth:   &dob,
		Balance:       decimal.NewFromInt(demoBalance),
		BonusBalance:  decimal.NewFromInt(0),
		AccountStatus: "active",
		IsVerified:    true,
		Currency:      "USD",
		Country:       "US",
	}
	if err := config.DB.Create(&user).Error; err != nil {
		log.Fatalf("seed: could not create demo user: %v", err)
	}
	log.Printf("seed: created demo user %s / %s (id %d, balance %d)", demoEmail, demoPassword, user.ID, demoBalance)
}
