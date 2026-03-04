package main

import (
	"fmt"
	"log"

	"agent-commerce/internal/blockchain"
	"agent-commerce/internal/config"
	"agent-commerce/internal/handler"
	"agent-commerce/internal/service"

	"github.com/gin-gonic/gin"
)

func main() {
	agentID := config.ParseArgs()
	if agentID == "" {
		fmt.Println("Usage: ./agent a  # Run as Agent A")
		fmt.Println("       ./agent b  # Run as Agent B")
		log.Fatal("Please specify agent ID: a or b")
	}

	cfg, err := config.Load(agentID)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	log.Printf("Starting Agent %s on port %s", agentID, cfg.Port)
	log.Printf("Wallet: %s", cfg.WalletAddress)

	ethClient, err := blockchain.NewETHClient(cfg.RPCURL, cfg.PrivateKey)
	if err != nil {
		log.Fatalf("Failed to initialize ETH client: %v", err)
	}

	log.Printf("Connected to %s, ChainID: %s", cfg.Network, ethClient.ChainID())

	agentService := service.NewAgentService(ethClient, cfg.MiniMaxAPIKey, cfg.PeerAgentURL)

	h := handler.NewHandler(cfg, ethClient, agentService)

	r := gin.Default()

	// CORS middleware
	r.Use(func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	})

	r.GET("/health", h.Health)
	r.GET("/api/ask", h.AskAgent)
	r.GET("/call-peer", h.CallPeer)
	r.POST("/call-peer", h.CallPeer)

	addr := fmt.Sprintf(":%s", cfg.Port)
	log.Printf("Server starting on http://localhost%s", addr)
	if err := r.Run(addr); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
