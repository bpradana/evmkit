// Package payments shows how to keep a payment key stable across RPC failures.
package payments

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
)

// Submit associates a business payment with a journal entry.
// The returned pending handle can be used to wait after an uncertain broadcast.
func Submit(ctx context.Context, wallet *evmkit.Wallet, id string, recipient common.Address, amount *big.Int) (*evmkit.Pending, error) {
	if id == "" {
		return nil, errors.New("payment ID is required")
	}

	pending := wallet.Send(ctx, evmkit.Tx{
		To:    recipient,
		Value: amount,
	}, evmkit.Key(id))

	if err := pending.Err(); err != nil {
		return pending, fmt.Errorf("submit payment %q: %w", id, err)
	}

	return pending, nil
}
