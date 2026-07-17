package handlers

import (
	"crypto/rand"
	"encoding/json"
	"math/big"
	"net/http"

	"casino-backend/config"
	"casino-backend/models"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type spinReq struct {
	BetAmount string `json:"bet_amount" binding:"required"`
}

func winningSymbol(values [3]string) (string, bool) {
	candidate := ""
	for _, symbol := range values {
		if symbol != "wild" {
			if candidate == "" {
				candidate = symbol
			} else if symbol != candidate {
				return "", false
			}
		}
	}
	if candidate == "" {
		return "wild", true
	}
	return candidate, true
}

func payoutMultiplier(symbol string) int64 {
	switch symbol {
	case "crown":
		return 25
	case "bell":
		return 4
	default:
		return 10
	}
}

func Spin(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var req spinReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request"})
		return
	}

	bet, err := decimal.NewFromString(req.BetAmount)
	if err != nil || bet.LessThanOrEqual(decimal.Zero) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "bet amount must be positive"})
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

	grid := [3][3]string{}
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			idx, _ := rand.Int(rand.Reader, big.NewInt(6))
			grid[i][j] = []string{"crown", "gem", "star", "bell", "seven", "wild"}[idx.Int64()]
		}
	}

	paylines := []string{}
	winAmount := decimal.Zero
	for _, line := range [][3]int{{0, 1, 2}, {3, 4, 5}, {6, 7, 8}, {0, 4, 8}, {2, 4, 6}} {
		values := [3]string{grid[line[0]/3][line[0]%3], grid[line[1]/3][line[1]%3], grid[line[2]/3][line[2]%3]}
		if symbol, ok := winningSymbol(values); ok {
			paylines = append(paylines, symbol)
			multiplier := payoutMultiplier(symbol)
			winAmount = winAmount.Add(bet.Mul(decimal.NewFromInt(multiplier)))
		}
	}

	lineWins := int64(len(paylines))

	user.Balance = user.Balance.Sub(bet).Add(winAmount)
	if err := config.DB.Save(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not update balance"})
		return
	}

	betTx := models.Transaction{UserID: user.ID, Type: "bet", Amount: bet, BalanceAfter: user.Balance, Status: "succeeded"}
	if err := config.DB.Create(&betTx).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not log bet transaction"})
		return
	}
	if winAmount.GreaterThan(decimal.Zero) {
		winTx := models.Transaction{UserID: user.ID, Type: "win", Amount: winAmount, BalanceAfter: user.Balance, Status: "succeeded"}
		if err := config.DB.Create(&winTx).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not log win transaction"})
			return
		}
	}

	gridJSON, _ := json.Marshal(grid)
	paylinesJSON, _ := json.Marshal(paylines)
	round := models.GameRound{UserID: user.ID, BetAmount: bet, WinAmount: winAmount, GridResult: gridJSON, PaylinesHit: paylinesJSON}
	if err := config.DB.Create(&round).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not save game round"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "spin complete", "data": gin.H{"grid": grid, "win_amount": winAmount, "line_count": lineWins, "new_balance": user.Balance, "paylines": paylines}})
}

func History(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var rounds []models.GameRound
	if err := config.DB.Where("user_id = ?", userID).Order("created_at desc").Find(&rounds).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not load history"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "history loaded", "data": gin.H{"rounds": rounds}})
}
