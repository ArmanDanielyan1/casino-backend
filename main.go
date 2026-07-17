package main

import (
	"log"
	"os"

	"casino-backend/config"
	"casino-backend/routes"
	"github.com/joho/godotenv"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, continuing with environment variables")
	}

	if os.Getenv("JWT_SECRET") == "" {
		_ = os.Setenv("JWT_SECRET", "demo-secret")
	}

	if _, err := config.ConnectDatabase(); err != nil {
		log.Fatalf("database connection failed: %v", err)
	}

	r := routes.SetupRouter()
	log.Println("casino backend listening on :8080")
	if err := r.Run(":8080"); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
