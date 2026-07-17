package handlers

import (
	"encoding/json"
	"net/http"

	"casino-backend/config"
	"casino-backend/games/blazing"
	"casino-backend/models"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type blazingSpinReq struct {
	BetAmount string `json:"bet_amount" binding:"required"`
}

// BlazingSpin plays one round of Blazing Fruits. It debits the stake, runs the
// engine, credits the win, and persists both the balance movement and the round.
// Money is settled server-side, so a client that skips the animation cannot
// change the outcome.
func BlazingSpin(c *gin.Context) {
	userID, _ := c.Get("user_id")

	var req blazingSpinReq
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

	var user models.User
	if err := config.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "user not found"})
		return
	}
	if user.Balance.LessThan(bet) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "insufficient balance"})
		return
	}

	spin := blazing.Default().Play(blazing.CryptoRand{})

	// win = bet * winX100 / 100, rounded to cents.
	win := bet.Mul(decimal.NewFromInt(spin.TotalWinX100)).Div(hundred).Round(2)

	spinJSON, _ := json.Marshal(spin)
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
		round := models.GameRound{
			UserID:      user.ID,
			BetAmount:   bet,
			WinAmount:   win,
			GridResult:  spinJSON,
			PaylinesHit: []byte(`[]`),
		}
		return tx.Create(&round).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not settle round"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "spin complete",
		"data": gin.H{
			"spin":        spin,
			"win_amount":  win,
			"win_x100":    spin.TotalWinX100,
			"new_balance": user.Balance,
			"capped":      spin.Capped,
		},
	})
}

type blazingGambleReq struct {
	Amount string `json:"amount" binding:"required"`
	Guess  string `json:"guess" binding:"required"` // "red" or "black"
}

// cardSuits is indexed by suit 0..3. A red/black card gamble is a fair 50/50:
// two red suits, two black, so guessing the colour is an even-money bet with no
// house edge -- exactly like the real Blazing Fruits gamble ladder.
var cardSuits = [4]struct{ symbol, color string }{
	{"♣", "black"}, {"♦", "red"}, {"♥", "red"}, {"♠", "black"},
}

var cardRanks = [13]string{"A", "2", "3", "4", "5", "6", "7", "8", "9", "10", "J", "Q", "K"}

// BlazingGamble resolves one step of the double-or-nothing gamble. The player
// risks `amount` (their standing win, already credited by the spin) on the
// colour of a drawn card: a correct guess doubles it, a wrong one loses it.
// The amount is validated against the live balance so a loss can never overdraw
// and a client cannot gamble money it does not hold; because the flip is a fair
// 50/50 there is no edge to exploit by gambling any permitted amount.
func BlazingGamble(c *gin.Context) {
	userID, _ := c.Get("user_id")

	var req blazingGambleReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request"})
		return
	}
	if req.Guess != "red" && req.Guess != "black" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "guess must be red or black"})
		return
	}

	amount, err := decimal.NewFromString(req.Amount)
	if err != nil || amount.LessThanOrEqual(decimal.Zero) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "gamble amount must be positive"})
		return
	}
	if !amount.Equal(amount.Round(2)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "gamble amount must be in whole cents"})
		return
	}

	var user models.User
	if err := config.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "user not found"})
		return
	}
	if user.Balance.LessThan(amount) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "cannot gamble more than your balance"})
		return
	}

	// Draw one card from a 52-card deck with the crypto RNG.
	n := blazing.CryptoRand{}.Intn(52)
	suit, rank := n/13, n%13
	color := cardSuits[suit].color
	won := color == req.Guess

	gambleAmount := decimal.Zero
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		if won {
			user.Balance = user.Balance.Add(amount)
			gambleAmount = amount.Mul(decimal.NewFromInt(2))
		} else {
			user.Balance = user.Balance.Sub(amount)
		}
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		txType := "gamble_loss"
		if won {
			txType = "gamble_win"
		}
		t := models.Transaction{UserID: user.ID, Type: txType, Amount: amount, BalanceAfter: user.Balance, Status: "succeeded"}
		return tx.Create(&t).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not settle gamble"})
		return
	}

	message := "gamble lost"
	if won {
		message = "gamble won"
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": message,
		"data": gin.H{
			"won":           won,
			"card":          gin.H{"rank": cardRanks[rank], "suit": cardSuits[suit].symbol, "color": color},
			"amount":        amount,
			"gamble_amount": gambleAmount, // 2x on a win, 0 on a loss
			"new_balance":   user.Balance,
		},
	})
}
