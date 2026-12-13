// Package gas provides fee policies for evmkit wallets.
package gas

import (
	"context"
	"errors"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

// Auto uses the default EIP-1559 or legacy fee strategy.
func Auto() evmkit.GasStrategy {
	return evmkit.AutoFees()
}

type strategy func(context.Context, evmkit.FeeSource, *evmkit.Tx) (evmkit.Fees, error)

func (s strategy) Fees(ctx context.Context, c evmkit.FeeSource, tx *evmkit.Tx) (evmkit.Fees, error) {
	return s(ctx, c, tx)
}

// Fixed specifies a constant legacy gas price in wei.
func Fixed(price *big.Int) evmkit.GasStrategy {
	n := copyInt(price)

	return strategy(func(context.Context, evmkit.FeeSource, *evmkit.Tx) (evmkit.Fees, error) {
		if n == nil {
			return evmkit.Fees{}, errors.New("gas: fixed price is nil")
		}

		return evmkit.Fees{
			GasPrice: copyInt(n),
		}, nil
	})
}

// Capped rejects fees from another strategy if they exceed maxFee.
func Capped(maxFee *big.Int, inner ...evmkit.GasStrategy) evmkit.GasStrategy {
	limit := copyInt(maxFee)

	base := Auto()
	if len(inner) > 0 && inner[0] != nil {
		base = inner[0]
	}

	return strategy(func(ctx context.Context, c evmkit.FeeSource, tx *evmkit.Tx) (evmkit.Fees, error) {
		fees, err := base.Fees(ctx, c, tx)
		if err != nil {
			return fees, err
		}

		fee := fees.MaxFee
		if fees.GasPrice != nil {
			fee = fees.GasPrice
		}

		if limit == nil || limit.Sign() <= 0 || fee == nil {
			return fees, errors.New("gas: expected positive cap and valid fees")
		}

		if fee.Cmp(limit) > 0 {
			return fees, evmkit.ErrMaxFeeExceeded
		}

		return fees, nil
	})
}

// Percentile uses fee history rewards for the specified percentile on EIP-1559 chains.
func Percentile(p float64) evmkit.GasStrategy {
	return strategy(func(ctx context.Context, c evmkit.FeeSource, tx *evmkit.Tx) (evmkit.Fees, error) {
		if !(p >= 0 && p <= 100) {
			return evmkit.Fees{}, errors.New("gas: percentile must be between 0 and 100")
		}

		h, err := c.HeaderByNumber(ctx, nil)
		if err != nil {
			return evmkit.Fees{}, err
		}

		if h.BaseFee == nil {
			return Auto().Fees(ctx, c, tx)
		}

		source, ok := c.(interface{ RPC() evmkit.RPC })
		if !ok {
			return evmkit.Fees{}, errors.New("gas: percentile strategy requires RPC fee history")
		}

		var history struct {
			Reward [][]hexutil.Big
		}

		err = source.RPC().CallContext(ctx, &history, "eth_feeHistory", "0x5", "latest", []float64{p})
		if err != nil {
			return evmkit.Fees{}, err
		}

		total := new(big.Int)

		var count int64

		for _, row := range history.Reward {
			if len(row) > 0 {
				total.Add(total, (*big.Int)(&row[0]))

				count++
			}
		}

		if count == 0 {
			return evmkit.Fees{}, ethereum.NotFound
		}

		tip := total.Quo(total, big.NewInt(count))
		cap := new(big.Int).Lsh(h.BaseFee, 1)

		return evmkit.Fees{
			MaxFee:         cap.Add(cap, tip),
			MaxPriorityFee: tip,
		}, nil
	})
}

func copyInt(n *big.Int) *big.Int {
	if n == nil {
		return nil
	}

	return new(big.Int).Set(n)
}
