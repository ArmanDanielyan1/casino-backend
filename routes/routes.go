package routes

import (
	"casino-backend/handlers"
	"casino-backend/middleware"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
)

func SetupRouter() *gin.Engine {
	r := gin.Default()

	r.Use(cors.New(cors.Config{
		AllowOrigins:     []string{"http://localhost:3000", "http://localhost:5173"},
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Authorization"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
	}))

	// Liveness probe for Docker/compose health checks.
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	r.POST("/api/register", handlers.Register)
	r.POST("/api/login", handlers.Login)

	protected := r.Group("/api/protected")
	protected.Use(middleware.AuthRequired())
	protected.GET("/profile", handlers.Profile)
	protected.POST("/deposit", handlers.Deposit)
	protected.POST("/withdraw", handlers.Withdraw)
	protected.POST("/game/spin", handlers.Spin)
	protected.POST("/game/candy/spin", handlers.CandySpin)
	protected.POST("/game/candy/buy-freespins", handlers.CandyBuyFreeSpins)
	protected.POST("/game/blazing/spin", handlers.BlazingSpin)
	protected.POST("/game/blazing/gamble", handlers.BlazingGamble)
	protected.GET("/game/history", handlers.History)

	return r
}
