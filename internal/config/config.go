package config

import (
	"flag"
	"fmt"
	"math/big"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	AgentID       string
	Port          string
	WalletAddress string
	PrivateKey    string
	RPCURL        string
	PeerAgentURL  string
	MiniMaxAPIKey string
	Network       string
	Currency      string
}

var QueryPrice *big.Int

func Load(agentID string) (*Config, error) {
	err := godotenv.Load()
	if err != nil {
		fmt.Printf("Warning: .env file not found, using environment variables\n")
	}

	cfg := &Config{
		AgentID: agentID,
	}

	if agentID == "a" {
		cfg.Port = getEnv("AGENT_A_PORT", "8081")
		cfg.WalletAddress = getEnv("AGENT_A_WALLET", "")
		cfg.PrivateKey = getEnv("AGENT_A_PRIVATE_KEY", "")
		cfg.MiniMaxAPIKey = getEnv("AGENT_A_MINIMAX_API_KEY", "")
		cfg.PeerAgentURL = "http://localhost:8082"
	} else if agentID == "b" {
		cfg.Port = getEnv("AGENT_B_PORT", "8082")
		cfg.WalletAddress = getEnv("AGENT_B_WALLET", "")
		cfg.PrivateKey = getEnv("AGENT_B_PRIVATE_KEY", "")
		cfg.MiniMaxAPIKey = getEnv("AGENT_B_MINIMAX_API_KEY", "")
		cfg.PeerAgentURL = "http://localhost:8081"
	} else {
		return nil, fmt.Errorf("invalid agent id: %s (use 'a' or 'b')", agentID)
	}

	cfg.RPCURL = getEnv("RPC_URL", "https://sepolia.infura.io/v3/770ef29fb44f4ce3a03d9dfbdd4d34bb")
	cfg.Network = getEnv("NETWORK", "sepolia")
	cfg.Currency = getEnv("CURRENCY", "ETH")

	priceStr := getEnv("QUERY_PRICE", "5000000000000000")
	QueryPrice = new(big.Int)
	QueryPrice.SetString(priceStr, 10)

	if cfg.WalletAddress == "" {
		return nil, fmt.Errorf("wallet address not configured for agent %s", agentID)
	}
	if cfg.PrivateKey == "" {
		return nil, fmt.Errorf("private key not configured for agent %s", agentID)
	}

	return cfg, nil
}

func GetQueryPrice() *big.Int {
	if QueryPrice == nil {
		QueryPrice = big.NewInt(5000000000000000)
	}
	return QueryPrice
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func ParseArgs() string {
	agentID := flag.String("agent", "", "Agent ID: a or b")
	flag.Parse()
	if agentID != nil && *agentID != "" {
		return *agentID
	}

	if len(os.Args) > 1 {
		return os.Args[1]
	}
	return ""
}
