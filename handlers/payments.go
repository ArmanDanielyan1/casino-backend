package handlers

import (
	"net/http"
	"os"
	"strings"

	"casino-backend/config"
	"casino-backend/models"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	stripe "github.com/stripe/stripe-go/v78"
	"github.com/stripe/stripe-go/v78/paymentintent"
	"gorm.io/gorm"
)

// testPaymentMethods maps Stripe's published test card numbers to the matching
// test PaymentMethod token. Stripe blocks raw card numbers on the API (even in
// test mode) for PCI reasons and tells you to use these tokens instead, so the
// user types a real test card number and the server resolves it to its token.
var testPaymentMethods = map[string]string{
	"4242424242424242": "pm_card_visa",                            // Visa — succeeds
	"4000056655665556": "pm_card_visa_debit",                      // Visa debit — succeeds
	"5555555555554444": "pm_card_mastercard",                      // Mastercard — succeeds
	"378282246310005":  "pm_card_amex",                            // Amex — succeeds
	"6011111111111117": "pm_card_discover",                        // Discover — succeeds
	"4000000000000002": "pm_card_chargeDeclined",                  // generic decline
	"4000000000009995": "pm_card_chargeDeclinedInsufficientFunds", // insufficient funds
	"4000000000000069": "pm_card_chargeDeclinedExpiredCard",       // expired card
	"4000000000000127": "pm_card_chargeDeclinedIncorrectCvc",      // incorrect CVC
}

type depositReq struct {
	Amount     string `json:"amount" binding:"required"`
	CardNumber string `json:"card_number" binding:"required"`
	ExpMonth   int64  `json:"exp_month" binding:"required"`
	ExpYear    int64  `json:"exp_year" binding:"required"`
	CVC        string `json:"cvc" binding:"required"`
}

// stripeConfigured reports whether a usable test key is set. The scaffold ships
// with a placeholder, so we refuse to call Stripe until a real test key exists.
func stripeConfigured(key string) bool {
	return key != "" && !strings.Contains(key, "your_key_here")
}

type withdrawReq struct {
	Amount string `json:"amount" binding:"required"`
}

func Deposit(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var req depositReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request"})
		return
	}

	amount, err := decimal.NewFromString(req.Amount)
	if err != nil || amount.LessThanOrEqual(decimal.Zero) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "amount must be positive"})
		return
	}
	if !amount.Equal(amount.Round(2)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "amount must be in whole cents"})
		return
	}

	// TEST MODE ONLY. Passing a raw card number to the Stripe API is permitted
	// with test keys; in live mode Stripe requires Stripe.js/Elements for PCI
	// compliance, so this handler must never run against a live key.
	key := os.Getenv("STRIPE_SECRET_KEY")
	if !stripeConfigured(key) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "payment provider not configured — set a Stripe test secret key (STRIPE_SECRET_KEY) in .env"})
		return
	}
	stripe.Key = key

	// Resolve the entered test card to its Stripe test PaymentMethod token, then
	// create and confirm a PaymentIntent in one step. A success card such as
	// 4242 4242 4242 4242 clears immediately; a decline card returns an error and
	// never reaches "succeeded".
	pmID, ok := testPaymentMethods[strings.ReplaceAll(req.CardNumber, " ", "")]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "unrecognised test card — use 4242 4242 4242 4242 (success) or 4000 0000 0000 0002 (decline)"})
		return
	}

	pi, err := paymentintent.New(&stripe.PaymentIntentParams{
		Amount:        stripe.Int64(amount.Mul(decimal.NewFromInt(100)).IntPart()),
		Currency:      stripe.String(string(stripe.CurrencyUSD)),
		PaymentMethod: stripe.String(pmID),
		Confirm:       stripe.Bool(true),
		AutomaticPaymentMethods: &stripe.PaymentIntentAutomaticPaymentMethodsParams{
			Enabled:        stripe.Bool(true),
			AllowRedirects: stripe.String("never"),
		},
	})
	if err != nil {
		// Declined cards surface here as a *stripe.Error with the decline reason.
		c.JSON(http.StatusPaymentRequired, gin.H{"success": false, "message": stripeMessage(err, "payment was declined")})
		return
	}

	// Credit the wallet only when Stripe reports the charge actually cleared.
	if pi.Status != stripe.PaymentIntentStatusSucceeded {
		c.JSON(http.StatusPaymentRequired, gin.H{
			"success": false,
			"message": "payment not completed (status: " + string(pi.Status) + "). Use a card that clears without authentication, e.g. 4242 4242 4242 4242.",
		})
		return
	}

	var user models.User
	if err := config.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "user not found"})
		return
	}

	ref := pi.ID
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		user.Balance = user.Balance.Add(amount)
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		record := models.Transaction{UserID: user.ID, Type: "deposit", Amount: amount, BalanceAfter: user.Balance, Status: "succeeded", StripeReference: &ref}
		return tx.Create(&record).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "payment succeeded but the wallet could not be updated"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "deposit successful", "data": gin.H{"payment_intent_id": pi.ID, "status": string(pi.Status), "amount": amount, "new_balance": user.Balance}})
}

// stripeMessage extracts a human-readable reason from a Stripe error, falling
// back to a generic message for non-Stripe errors.
func stripeMessage(err error, fallback string) string {
	if serr, ok := err.(*stripe.Error); ok && serr.Msg != "" {
		return serr.Msg
	}
	if err != nil && err.Error() != "" {
		return fallback + ": " + err.Error()
	}
	return fallback
}

func Withdraw(c *gin.Context) {
	userID, _ := c.Get("user_id")
	var req withdrawReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid request"})
		return
	}

	amount, err := decimal.NewFromString(req.Amount)
	if err != nil || amount.LessThanOrEqual(decimal.Zero) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "amount must be positive"})
		return
	}

	var user models.User
	if err := config.DB.First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "user not found"})
		return
	}
	if user.Balance.LessThan(amount) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "insufficient balance"})
		return
	}

	user.Balance = user.Balance.Sub(amount)
	if err := config.DB.Save(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not update balance"})
		return
	}

	ref := "simulated-withdrawal"
	tx := models.Transaction{UserID: user.ID, Type: "withdrawal", Amount: amount, BalanceAfter: user.Balance, Status: "succeeded", StripeReference: &ref}
	if err := config.DB.Create(&tx).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "could not log transaction"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "withdrawal processed", "data": gin.H{"amount": amount, "new_balance": user.Balance}})
}
