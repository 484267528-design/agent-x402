package blockchain

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

type ETHClient struct {
	client     *ethclient.Client
	chainID    *big.Int
	address    common.Address
	privateKey *ecdsa.PrivateKey
}

type TransactionInfo struct {
	From      common.Address
	To        common.Address
	Value     *big.Int
	BlockNum  uint64
	Hash      common.Hash
	Confirmed bool
}

func NewETHClient(rpcURL, privateKeyHex string) (*ETHClient, error) {
	client, err := ethclient.Dial(rpcURL)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to ETH client: %w", err)
	}

	chainID, err := client.NetworkID(context.Background())
	if err != nil {
		return nil, fmt.Errorf("failed to get chain ID: %w", err)
	}

	keyHex := strings.TrimPrefix(privateKeyHex, "0x")
	privateKey, err := crypto.HexToECDSA(keyHex)
	if err != nil {
		return nil, fmt.Errorf("invalid private key: %w", err)
	}

	address := crypto.PubkeyToAddress(privateKey.PublicKey)

	return &ETHClient{
		client:     client,
		chainID:    chainID,
		address:    address,
		privateKey: privateKey,
	}, nil
}

func (e *ETHClient) Address() common.Address {
	return e.address
}

func (e *ETHClient) ChainID() *big.Int {
	return e.chainID
}

func (e *ETHClient) GetBalance(ctx context.Context) (*big.Int, error) {
	return e.client.BalanceAt(ctx, e.address, nil)
}

func (e *ETHClient) GetNonce(ctx context.Context) (uint64, error) {
	return e.client.NonceAt(ctx, e.address, nil)
}

func (e *ETHClient) SendTransaction(ctx context.Context, to common.Address, value *big.Int) (common.Hash, error) {
	nonce, err := e.GetNonce(ctx)
	if err != nil {
		return common.Hash{}, fmt.Errorf("failed to get nonce: %w", err)
	}

	gasPrice, err := e.client.SuggestGasPrice(ctx)
	if err != nil {
		return common.Hash{}, fmt.Errorf("failed to suggest gas price: %w", err)
	}

	tx := types.NewTransaction(nonce, to, value, 21000, gasPrice, nil)

	signer := types.NewEIP155Signer(e.chainID)
	signedTx, err := types.SignTx(tx, signer, e.privateKey)
	if err != nil {
		return common.Hash{}, fmt.Errorf("failed to sign transaction: %w", err)
	}

	err = e.client.SendTransaction(ctx, signedTx)
	if err != nil {
		return common.Hash{}, fmt.Errorf("failed to send transaction: %w", err)
	}

	return signedTx.Hash(), nil
}

func (e *ETHClient) VerifyTransaction(ctx context.Context, txHash common.Hash, expectedTo common.Address, expectedValue *big.Int) (*TransactionInfo, error) {
	tx, isPending, err := e.client.TransactionByHash(ctx, txHash)
	if err != nil {
		return nil, fmt.Errorf("transaction not found: %w", err)
	}

	if isPending {
		return &TransactionInfo{Hash: txHash}, nil
	}

	txInfo := &TransactionInfo{
		To:        *tx.To(),
		Value:     tx.Value(),
		Hash:      txHash,
		From:      common.Address{},
		Confirmed: false,
	}

	receipt, err := e.client.TransactionReceipt(ctx, txHash)
	if err != nil {
		return nil, fmt.Errorf("failed to get receipt: %w", err)
	}
	txInfo.BlockNum = receipt.BlockNumber.Uint64()
	txInfo.Confirmed = receipt.Status == 1

	signer := types.NewEIP155Signer(e.chainID)
	msg, err := signer.Sender(tx)
	if err != nil {
		return nil, fmt.Errorf("failed to get sender: %w", err)
	}
	txInfo.From = msg

	if txInfo.To != expectedTo {
		return nil, fmt.Errorf("recipient mismatch: expected %s, got %s", expectedTo.Hex(), txInfo.To.Hex())
	}

	if txInfo.Value.Cmp(expectedValue) < 0 {
		return nil, fmt.Errorf("value mismatch: expected >= %s, got %s", expectedValue.String(), txInfo.Value.String())
	}

	return txInfo, nil
}

func (e *ETHClient) WaitForConfirmation(ctx context.Context, txHash common.Hash, timeout time.Duration) (*types.Receipt, error) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	timeoutChan := time.After(timeout)

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timeoutChan:
			return nil, fmt.Errorf("timeout waiting for transaction confirmation")
		case <-ticker.C:
			receipt, err := e.client.TransactionReceipt(ctx, txHash)
			if err == ethereum.NotFound {
				continue
			}
			if err != nil {
				return nil, err
			}
			return receipt, nil
		}
	}
}

func (e *ETHClient) GetClient() *ethclient.Client {
	return e.client
}
