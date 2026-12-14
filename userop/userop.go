// Package userop submits ERC-4337 EntryPoint v0.7 and v0.8 operations to a bundler.
package userop

import (
	"context"
	"errors"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

// Operation uses the ERC-7769 RPC representation for EntryPoint v0.7 and v0.8.
type Operation struct {
	Sender                        common.Address              `json:"sender"`
	Nonce                         *hexutil.Big                `json:"nonce"`
	Factory                       *common.Address             `json:"factory,omitempty"`
	FactoryData                   hexutil.Bytes               `json:"factoryData,omitempty"`
	CallData                      hexutil.Bytes               `json:"callData"`
	CallGasLimit                  hexutil.Uint64              `json:"callGasLimit"`
	VerificationGasLimit          hexutil.Uint64              `json:"verificationGasLimit"`
	PreVerificationGas            hexutil.Uint64              `json:"preVerificationGas"`
	MaxFeePerGas                  *hexutil.Big                `json:"maxFeePerGas"`
	MaxPriorityFeePerGas          *hexutil.Big                `json:"maxPriorityFeePerGas"`
	Paymaster                     *common.Address             `json:"paymaster,omitempty"`
	PaymasterVerificationGasLimit *hexutil.Uint64             `json:"paymasterVerificationGasLimit,omitempty"`
	PaymasterPostOpGasLimit       *hexutil.Uint64             `json:"paymasterPostOpGasLimit,omitempty"`
	PaymasterData                 hexutil.Bytes               `json:"paymasterData,omitempty"`
	Signature                     hexutil.Bytes               `json:"signature"`
	Authorization                 *types.SetCodeAuthorization `json:"eip7702Auth,omitempty"`
}

// GasEstimate is the bundler's estimate for an operation.
type GasEstimate struct {
	CallGasLimit                  hexutil.Uint64 `json:"callGasLimit"`
	VerificationGasLimit          hexutil.Uint64 `json:"verificationGasLimit"`
	PreVerificationGas            hexutil.Uint64 `json:"preVerificationGas"`
	PaymasterVerificationGasLimit hexutil.Uint64 `json:"paymasterVerificationGasLimit"`
	PaymasterPostOpGasLimit       hexutil.Uint64 `json:"paymasterPostOpGasLimit"`
}

// Receipt contains the bundler's execution result and outer transaction receipt.
type Receipt struct {
	UserOpHash    common.Hash    `json:"userOpHash"`
	EntryPoint    common.Address `json:"entryPoint"`
	Sender        common.Address `json:"sender"`
	Nonce         *hexutil.Big   `json:"nonce"`
	ActualGasCost *hexutil.Big   `json:"actualGasCost"`
	ActualGasUsed *hexutil.Big   `json:"actualGasUsed"`
	Success       bool           `json:"success"`
	Reason        hexutil.Bytes  `json:"reason"`
	Logs          []types.Log    `json:"logs"`
	Transaction   *types.Receipt `json:"receipt"`
}

// Bundler holds an ERC-7769 RPC client and an EntryPoint address.
type Bundler struct {
	rpc        evmkit.RPC
	entryPoint common.Address
}

// New creates a bundler client. rpc can be a go-ethereum RPC client connected
// directly to a bundler or an evmkit RPC connected to a compatible provider.
func New(rpc evmkit.RPC, entryPoint common.Address) (*Bundler, error) {
	if rpc == nil || entryPoint == (common.Address{}) {
		return nil, errors.New("userop: bundler RPC and entry point are required")
	}

	return &Bundler{
		rpc:        rpc,
		entryPoint: entryPoint,
	}, nil
}

// SupportedEntryPoints lists the addresses supported by the bundler.
func (b *Bundler) SupportedEntryPoints(ctx context.Context) ([]common.Address, error) {
	var result []common.Address

	err := b.rpc.CallContext(ctx, &result, "eth_supportedEntryPoints")

	return result, err
}

// EstimateGas asks the bundler to simulate and estimate the operation.
func (b *Bundler) EstimateGas(ctx context.Context, op Operation) (GasEstimate, error) {
	var result GasEstimate

	err := b.rpc.CallContext(ctx, &result, "eth_estimateUserOperationGas", op, b.entryPoint)

	return result, err
}

// Send submits an operation with the signature expected by its smart account.
func (b *Bundler) Send(ctx context.Context, op Operation) (common.Hash, error) {
	var hash common.Hash

	err := b.rpc.CallContext(ctx, &hash, "eth_sendUserOperation", op, b.entryPoint)

	return hash, err
}

// Receipt returns nil while the operation has no receipt.
func (b *Bundler) Receipt(ctx context.Context, hash common.Hash) (*Receipt, error) {
	var result *Receipt

	err := b.rpc.CallContext(ctx, &result, "eth_getUserOperationReceipt", hash)
	if errors.Is(err, evmkit.ErrNotFound) {
		return nil, nil
	}

	return result, err
}
