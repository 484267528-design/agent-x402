package handler

import (
	"fmt"
	"io"
	"net/http"

	"agent-commerce/internal/blockchain"
	"agent-commerce/internal/config"
	"agent-commerce/internal/payment"
	"agent-commerce/internal/service"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	ethClient *blockchain.ETHClient
	agent     *service.AgentService
	config    *config.Config
}

func NewHandler(cfg *config.Config, ethClient *blockchain.ETHClient, agent *service.AgentService) *Handler {
	return &Handler{
		ethClient: ethClient,
		agent:     agent,
		config:    cfg,
	}
}

func (h *Handler) Health(c *gin.Context) {
	balance, err := h.ethClient.GetBalance(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get balance"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":      "running",
		"agent":       h.config.AgentID,
		"wallet":      h.ethClient.Address().Hex(),
		"balance":     balance.String(),
		"balance_eth": fmt.Sprintf("%.6f", float64(balance.Int64())/1e18),
		"network":     h.config.Network,
		"price_eth":   "0.005",
	})
}

func (h *Handler) AskAgent(c *gin.Context) {
	resource := "/api/ask"
	txHash := c.Query("txHash")

	if txHash == "" {
		h.handleChallenge(c, resource)
		return
	}

	h.handlePaidRequest(c, resource, txHash)
}

func (h *Handler) handleChallenge(c *gin.Context, resource string) {
	price := config.GetQueryPrice()

	x402Resp := payment.NewX402Response(
		h.ethClient.Address(),
		price,
		h.config.Network,
		h.config.Currency,
		resource,
	)

	c.JSON(http.StatusPaymentRequired, x402Resp)
}

func (h *Handler) handlePaidRequest(c *gin.Context, resource, txHash string) {
	price := config.GetQueryPrice()

	expectedTo := h.ethClient.Address()
	txInfo, err := h.ethClient.VerifyTransaction(c.Request.Context(), common.HexToHash(txHash), expectedTo, price)
	if err != nil {
		price := config.GetQueryPrice()
		x402Resp := payment.NewX402Response(
			h.ethClient.Address(),
			price,
			h.config.Network,
			h.config.Currency,
			resource,
		)
		x402Resp.Message = fmt.Sprintf("payment verification failed: %v", err)
		c.JSON(http.StatusPaymentRequired, x402Resp)
		return
	}

	// Try to get message from body or query
	var req struct {
		Message string `json:"message"`
	}
	c.ShouldBindJSON(&req)
	if req.Message == "" {
		req.Message = c.Query("message")
	}

	data := h.agent.ProcessRequestWithMessage(resource, req.Message)

	c.JSON(http.StatusOK, payment.DataResponse{
		Data:        data,
		Verified:    true,
		TxHash:      txHash,
		BlockNumber: txInfo.BlockNum,
	})
}

func (h *Handler) CallPeer(c *gin.Context) {
	// Support both JSON and query parameters
	target := c.PostForm("target")
	message := c.PostForm("message")

	if target == "" {
		target = c.Query("target")
	}
	if message == "" {
		message = c.Query("message")
	}

	// Also try JSON if no form data
	if target == "" || message == "" {
		var req struct {
			Target  string `json:"target"`
			Message string `json:"message"`
		}
		c.ShouldBindJSON(&req)
		if req.Target != "" {
			target = req.Target
		}
		if req.Message != "" {
			message = req.Message
		}
	}

	if target == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "target is required (use 'a' or 'b')"})
		return
	}
	if message == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "message is required"})
		return
	}

	var peerURL string
	if target == "a" {
		peerURL = "http://localhost:8081"
	} else if target == "b" {
		peerURL = "http://localhost:8082"
	} else {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid target: use 'a' or 'b'"})
		return
	}

	result, err := h.agent.CallPeerAgent(c.Request.Context(), peerURL, "/api/ask", message)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	if result.X402 != nil {
		c.JSON(http.StatusPaymentRequired, gin.H{
			"requires_payment": true,
			"payment":          result.X402.Payment,
			"target":           target,
			"message":          "Please send ETH payment first",
		})
		return
	}

	c.JSON(http.StatusOK, result)
}

func (h *Handler) ProcessBody(body io.Reader) map[string]interface{} {
	return h.agent.ProcessRequest("/api/ask", body)
}
