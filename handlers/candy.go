package handlers

import (
	"encoding/json"
	"net/http"

	"casino-backend/config"
	"casino-backend/games/candy"
	"casino-backend/models"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type candySpinReq struct {
	BetAmount string `json:"bet_amount" binding:"required"`
}

// hundred is the x100 fixed-point scale the engine reports wins in.
var hundred = decimal.NewFromInt(100)

// CandySpin plays one round of Candy Cascade. It debits the stake, runs the
// engine, credits the win, and persists both the balance movement and the round.
// The full round (every tumble, free spin and bomb) is returned so the client
// can animate it; the server has already settled the money, so a client that
// skips the animation cannot change the outcome.
func CandySpin(c *gin.Context) {
	userID, _ := c.Get("user_id")

	var req candySpinReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request"})
		return
	}

	bet, err := decimal.NewFromString(req.BetAmount)
	if err != nil || bet.LessThanOrEqual(decimal.Zero) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "bet amount must be positive"})
		return
	}
	// Guard against fractional-cent stakes: the ledger is numeric(18,2).
	if !bet.Equal(bet.Round(2)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "bet amount must be in whole cents"})
		return
	}

	var user models.User
	if err := config.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "user not found"})
		return
	}
	if user.Balance.LessThan(bet) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "insufficient balance"})
		return
	}

	round := candy.Default().Play(candy.CryptoRand{})

	// win = bet * winX100 / 100, rounded to cents (banker-safe half-up).
	win := bet.Mul(decimal.NewFromInt(round.TotalWinX100)).Div(hundred).Round(2)

	// Settle the whole round inside a transaction so a mid-write failure can
	// never leave the balance debited without the round recorded, or vice versa.
	roundJSON, _ := json.Marshal(round)
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		user.Balance = user.Balance.Sub(bet).Add(win)
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		betTx := models.Transaction{UserID: user.ID, Type: "bet", Amount: bet, BalanceAfter: user.Balance, Status: "succeeded"}
		if err := tx.Create(&betTx).Error; err != nil {
			return err
		}
		if win.GreaterThan(decimal.Zero) {
			winTx := models.Transaction{UserID: user.ID, Type: "win", Amount: win, BalanceAfter: user.Balance, Status: "succeeded"}
			if err := tx.Create(&winTx).Error; err != nil {
				return err
			}
		}
		gr := models.GameRound{
			UserID:      user.ID,
			BetAmount:   bet,
			WinAmount:   win,
			GridResult:  roundJSON,
			PaylinesHit: []byte(`[]`),
		}
		return tx.Create(&gr).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not settle round"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "spin complete",
		"data": gin.H{
			"round":       round,
			"win_amount":  win,
			"win_x100":    round.TotalWinX100,
			"new_balance": user.Balance,
			"free_spins":  round.Base.FreeSpinsAwarded,
			"bonus":       round.Base.FreeSpinsAwarded > 0,
			"capped":      round.Capped,
		},
	})
}

// buyFreeSpinsCostX is the buy-feature price as a multiple of the bet: buying
// the bonus costs 100x the bet, matching the genre standard and the engine's
// bought-bonus maths (measured ~96.9% RTP in cmd/candysim -buy).
const buyFreeSpinsCostX = 100

// CandyBuyFreeSpins purchases the Candy Cascade free-spins bonus outright. The
// player pays buyFreeSpinsCostX times the bet and drops straight into the bonus
// (no base spin), so the returned round carries only free spins. Money is
// settled exactly like a normal spin: debit the cost, run the engine, credit the
// win, and persist both inside one transaction. The stake recorded is the full
// buy cost; wins still pay relative to the base bet, as free spins always do.
func CandyBuyFreeSpins(c *gin.Context) {
	userID, _ := c.Get("user_id")

	var req candySpinReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request"})
		return
	}

	bet, err := decimal.NewFromString(req.BetAmount)
	if err != nil || bet.LessThanOrEqual(decimal.Zero) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "bet amount must be positive"})
		return
	}
	if !bet.Equal(bet.Round(2)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "bet amount must be in whole cents"})
		return
	}

	// The buy price is a clean multiple of a two-decimal bet, so it too lands on
	// whole cents and never needs rounding.
	cost := bet.Mul(decimal.NewFromInt(buyFreeSpinsCostX))

	var user models.User
	if err := config.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "user not found"})
		return
	}
	if user.Balance.LessThan(cost) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "insufficient balance to buy free spins"})
		return
	}

	round := candy.Default().PlayBonus(candy.CryptoRand{})

	// win = bet * winX100 / 100 -- free spins pay against the base bet, not the
	// buy cost, exactly as a triggered bonus does.
	win := bet.Mul(decimal.NewFromInt(round.TotalWinX100)).Div(hundred).Round(2)

	roundJSON, _ := json.Marshal(round)
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		user.Balance = user.Balance.Sub(cost).Add(win)
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		betTx := models.Transaction{UserID: user.ID, Type: "bet", Amount: cost, BalanceAfter: user.Balance, Status: "succeeded"}
		if err := tx.Create(&betTx).Error; err != nil {
			return err
		}
		if win.GreaterThan(decimal.Zero) {
			winTx := models.Transaction{UserID: user.ID, Type: "win", Amount: win, BalanceAfter: user.Balance, Status: "succeeded"}
			if err := tx.Create(&winTx).Error; err != nil {
				return err
			}
		}
		gr := models.GameRound{
			UserID:      user.ID,
			BetAmount:   cost,
			WinAmount:   win,
			GridResult:  roundJSON,
			PaylinesHit: []byte(`[]`),
		}
		return tx.Create(&gr).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not settle bonus"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "free spins purchased",
		"data": gin.H{
			"round":       round,
			"win_amount":  win,
			"win_x100":    round.TotalWinX100,
			"cost":        cost,
			"new_balance": user.Balance,
			"free_spins":  round.Base.FreeSpinsAwarded,
			"bonus":       true,
			"capped":      round.Capped,
		},
	})
}
