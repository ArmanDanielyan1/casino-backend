package handlers

import (
	"net/http"

	"casino-backend/config"
	"casino-backend/models"
	"github.com/gin-gonic/gin"
)

func Profile(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "unauthorized"})
		return
	}

	var user models.User
	if err := config.DB.Preload("Transactions").Preload("GameRounds").First(&user, userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "user not found"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "profile loaded", "data": gin.H{"user": user}})
}
