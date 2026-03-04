package payment

import (
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

type PaymentRequest struct {
	TxHash    string `json:"txHash"`
	Resource  string `json:"resource"`
	Timestamp int64  `json:"timestamp"`
}

type X402Response struct {
	Error     string      `json:"error"`
	Message   string      `json:"message"`
	Payment   PaymentInfo `json:"payment"`
	Retryable bool        `json:"retryable"`
}

type PaymentInfo struct {
	PayTo         string `json:"payTo"`
	Amount        string `json:"amount"`
	AmountDecimal string `json:"amountDecimal"`
	Network       string `json:"network"`
	Currency      string `json:"currency"`
	Resource      string `json:"resource"`
	Description   string `json:"description"`
}

type DataResponse struct {
	Data        interface{} `json:"data"`
	Verified    bool        `json:"verified"`
	TxHash      string      `json:"txHash,omitempty"`
	BlockNumber uint64      `json:"blockNumber,omitempty"`
}

func NewX402Response(payTo common.Address, amount *big.Int, network, currency, resource string) X402Response {
	return X402Response{
		Error:   "payment_required",
		Message: "Payment required to access this resource",
		Payment: PaymentInfo{
			PayTo:         payTo.Hex(),
			Amount:        amount.String(),
			AmountDecimal: fmt.Sprintf("%.6f", float64(amount.Int64())/1e18),
			Network:       network,
			Currency:      currency,
			Resource:      resource,
			Description:   "Payment required for " + resource,
		},
		Retryable: false,
	}
}

func BuildPaymentRequest(txHash, resource string) PaymentRequest {
	return PaymentRequest{
		TxHash:    txHash,
		Resource:  resource,
		Timestamp: 0,
	}
}

func ParseX402Response(body []byte) (*X402Response, error) {
	var resp X402Response
	err := json.Unmarshal(body, &resp)
	if err != nil {
		return nil, fmt.Errorf("failed to parse x402 response: %w", err)
	}
	return &resp, nil
}

func ParsePaymentAmount(amountStr string) (*big.Int, error) {
	amount := new(big.Int)
	_, ok := amount.SetString(amountStr, 10)
	if !ok {
		return nil, fmt.Errorf("invalid amount: %s", amountStr)
	}
	return amount, nil
}
