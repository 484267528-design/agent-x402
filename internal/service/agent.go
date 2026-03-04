package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"agent-commerce/internal/blockchain"
	"agent-commerce/internal/payment"

	"github.com/ethereum/go-ethereum/common"
	"github.com/sashabaranov/go-openai"
)

type AgentService struct {
	ethClient  *blockchain.ETHClient
	miniMaxAPI string
	peerURL    string
}

type MiniMaxRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
	Stream   bool      `json:"stream"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type MiniMaxResponse struct {
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage"`
}

type Choice struct {
	Message Message `json:"message"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

type PeerResponse struct {
	Status        int                    `json:"status"`
	X402          *payment.X402Response  `json:"x402,omitempty"`
	Data          map[string]interface{} `json:"data,omitempty"`
	TxHash        string                 `json:"txHash,omitempty"`
	Error         string                 `json:"error,omitempty"`
	PaymentAmount string                 `json:"paymentAmount,omitempty"`
	PaymentTo     string                 `json:"paymentTo,omitempty"`
	BalanceBefore string                 `json:"balanceBefore,omitempty"`
	BalanceAfter  string                 `json:"balanceAfter,omitempty"`
}

func NewAgentService(ethClient *blockchain.ETHClient, apiKey, peerURL string) *AgentService {
	return &AgentService{
		ethClient:  ethClient,
		miniMaxAPI: apiKey,
		peerURL:    peerURL,
	}
}

func (s *AgentService) ProcessRequest(resource string, body io.Reader) map[string]interface{} {
	result := map[string]interface{}{
		"resource":  resource,
		"timestamp": time.Now().Unix(),
	}

	if body != nil {
		bodyBytes, err := io.ReadAll(body)
		if err == nil && len(bodyBytes) > 0 {
			var req struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(bodyBytes, &req) == nil && req.Message != "" {
				return s.processWithMessage(resource, req.Message)
			}
		}
	}

	switch resource {
	case "/api/ask":
		result["data"] = "Please provide a message in request body"
	}

	return result
}

func (s *AgentService) ProcessRequestWithMessage(resource, message string) map[string]interface{} {
	return s.processWithMessage(resource, message)
}

func (s *AgentService) processWithMessage(resource, message string) map[string]interface{} {
	result := map[string]interface{}{
		"resource":  resource,
		"timestamp": time.Now().Unix(),
		"message":   message,
	}

	if message == "" {
		result["data"] = "Please provide a message"
		return result
	}

	aiResponse, err := s.CallMiniMax(message)
	if err != nil {
		result["data"] = fmt.Sprintf("Error: %v", err)
	} else {
		result["data"] = aiResponse
	}

	return result
}

func (s *AgentService) CallMiniMax(prompt string) (string, error) {
	if s.miniMaxAPI == "" {
		return "", fmt.Errorf("MiniMax API key not configured")
	}

	config := openai.DefaultConfig(s.miniMaxAPI)
	config.BaseURL = "https://api.minimax.chat/v1"

	client := openai.NewClientWithConfig(config)

	ctx := context.Background()

	// Force Chinese response, no thinking
	promptWithLanguage := "请用中文直接回答，不需要解释: " + prompt

	resp, err := client.CreateChatCompletion(
		ctx,
		openai.ChatCompletionRequest{
			Model: "MiniMax-M2.5",
			Messages: []openai.ChatCompletionMessage{
				{Role: "user", Content: promptWithLanguage},
			},
		},
	)
	if err != nil {
		return "", fmt.Errorf("MiniMax API error: %v", err)
	}

	if len(resp.Choices) == 0 {
		return "", fmt.Errorf("no response from MiniMax")
	}

	content := resp.Choices[0].Message.Content

	// Remove thinking tags completely
	re := regexp.MustCompile(`(?s)<think>.*?</think>`)
	content = re.ReplaceAllString(content, "")

	return strings.TrimSpace(content), nil
}

func (s *AgentService) CallPeerAgent(ctx context.Context, peerURL, resource, message string) (*PeerResponse, error) {
	if peerURL == "" {
		return nil, fmt.Errorf("peer URL not configured")
	}

	// Use query parameter to pass message
	reqURL := fmt.Sprintf("%s%s?message=%s", peerURL, resource, url.QueryEscape(message))
	resp, err := http.Get(reqURL)
	if err != nil {
		return nil, fmt.Errorf("failed to call peer: %w", err)
	}
	defer resp.Body.Close()

	// Check if 402 Payment Required
	if resp.StatusCode == http.StatusPaymentRequired {
		body, _ := io.ReadAll(resp.Body)
		x402Resp, err := payment.ParseX402Response(body)
		if err != nil {
			return nil, fmt.Errorf("failed to parse 402 response: %w", err)
		}

		// Parse payment amount
		amount, err := payment.ParsePaymentAmount(x402Resp.Payment.Amount)
		if err != nil {
			return nil, err
		}

		// Get balance before payment
		balanceBefore, err := s.ethClient.GetBalance(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get balance: %w", err)
		}

		if balanceBefore.Cmp(amount) < 0 {
			return nil, fmt.Errorf("insufficient balance: have %s ETH, need %s ETH",
				fmt.Sprintf("%.6f", float64(balanceBefore.Int64())/1e18),
				fmt.Sprintf("%.6f", float64(amount.Int64())/1e18))
		}

		// Send payment transaction
		txHash, err := s.ethClient.SendTransaction(ctx, common.HexToAddress(x402Resp.Payment.PayTo), amount)
		if err != nil {
			return nil, fmt.Errorf("payment failed: %w", err)
		}

		// Wait for transaction to be confirmed (max 30 seconds)
		confirmCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		_, err = s.ethClient.WaitForConfirmation(confirmCtx, txHash, 30*time.Second)
		if err != nil {
			return nil, fmt.Errorf("transaction confirmation failed: %w", err)
		}

		// Get balance after payment
		balanceAfter, err := s.ethClient.GetBalance(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get balance: %w", err)
		}

		// Retry with txHash and message
		retryURL := fmt.Sprintf("%s%s?txHash=%s&message=%s", peerURL, resource, txHash.Hex(), url.QueryEscape(message))
		retryResp, err := http.Get(retryURL)
		if err != nil {
			return nil, fmt.Errorf("retry failed: %w", err)
		}
		defer retryResp.Body.Close()

		var result PeerResponse
		if err := json.NewDecoder(retryResp.Body).Decode(&result); err != nil {
			return nil, fmt.Errorf("failed to parse response: %w", err)
		}

		result.TxHash = txHash.Hex()
		result.PaymentAmount = fmt.Sprintf("%.6f", float64(amount.Int64())/1e18)
		result.PaymentTo = x402Resp.Payment.PayTo
		result.BalanceBefore = fmt.Sprintf("%.6f", float64(balanceBefore.Int64())/1e18)
		result.BalanceAfter = fmt.Sprintf("%.6f", float64(balanceAfter.Int64())/1e18)
		return &result, nil
	}

	// Success without payment required
	var data map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&data)

	return &PeerResponse{
		Status: resp.StatusCode,
		Data:   data,
	}, nil
}

func (s *AgentService) GetMiniMaxResponse(prompt string) (string, error) {
	return s.CallMiniMax(prompt)
}

func (s *AgentService) SetPeerURL(url string) {
	s.peerURL = url
}
