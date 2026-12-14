package evmkit

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

// Fees configures either a legacy price or an EIP-1559 cap and tip.
type Fees struct {
	GasPrice       *big.Int
	MaxFee         *big.Int
	MaxPriorityFee *big.Int
}

// FeeSource exposes state used by fee strategies.
type FeeSource interface {
	HeaderByNumber(context.Context, *big.Int) (*types.Header, error)
	SuggestGasPrice(context.Context) (*big.Int, error)
	SuggestGasTipCap(context.Context) (*big.Int, error)
}

// GasStrategy computes default fees for a transaction.
type GasStrategy interface {
	Fees(context.Context, FeeSource, *Tx) (Fees, error)
}

type automaticFees struct{}

// AutoFees returns the default EIP-1559 or legacy strategy.
func AutoFees() GasStrategy {
	return automaticFees{}
}

func (automaticFees) Fees(ctx context.Context, c FeeSource, _ *Tx) (Fees, error) {
	header, err := c.HeaderByNumber(ctx, nil)
	if err != nil {
		return Fees{}, err
	}

	if header.BaseFee == nil {
		fee, err := c.SuggestGasPrice(ctx)

		return Fees{
			GasPrice: fee,
		}, err
	}

	var tip *big.Int

	if client, ok := c.(*Client); ok {
		var history struct {
			Reward [][]hexutil.Big
		}
		if err := client.RPC().CallContext(ctx, &history, "eth_feeHistory", "0x5", "latest", []int{50}); err == nil {
			var rewards []*big.Int

			for _, block := range history.Reward {
				if len(block) > 0 {
					rewards = append(rewards, (*big.Int)(&block[0]))
				}
			}

			if len(rewards) > 0 {
				tip = median(rewards)
			}
		}
	}

	if tip == nil || tip.Sign() == 0 {
		tip, err = c.SuggestGasTipCap(ctx)
		if err != nil {
			return Fees{}, err
		}
	}

	cap := new(big.Int).Lsh(header.BaseFee, 1)

	return Fees{
		MaxFee:         cap.Add(cap, tip),
		MaxPriorityFee: tip,
	}, nil
}

func median(a []*big.Int) *big.Int {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j].Cmp(a[j-1]) < 0; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}

	return a[len(a)/2]
}

func (c *Client) fees(ctx context.Context, tx Tx, opts txOptions) (Fees, error) {
	fees := Fees{
		tx.GasPrice,
		tx.MaxFee,
		tx.MaxPriorityFee,
	}
	if fees.GasPrice != nil && (fees.MaxFee != nil || fees.MaxPriorityFee != nil) {
		return Fees{}, fmt.Errorf("%w: legacy and EIP-1559 fees are mutually exclusive", ErrInvalidFees)
	}

	if opts.legacy {
		if fees.MaxFee != nil || fees.MaxPriorityFee != nil {
			return Fees{}, fmt.Errorf("%w: Legacy cannot use EIP-1559 fees", ErrInvalidFees)
		}

		if fees.GasPrice == nil {
			var err error

			fees.GasPrice, err = c.SuggestGasPrice(ctx)
			if err != nil {
				return Fees{}, err
			}
		}
	}

	if fees.GasPrice == nil && (fees.MaxFee == nil || fees.MaxPriorityFee == nil) {
		strategy := opts.gas
		if strategy == nil {
			strategy = c.gas
		}

		if strategy == nil {
			strategy = AutoFees()
		}

		base, err := strategy.Fees(ctx, c, &tx)
		if err != nil {
			return Fees{}, err
		}

		if fees.MaxFee == nil && fees.MaxPriorityFee == nil && base.GasPrice != nil {
			fees = base
		} else {
			if fees.MaxFee == nil {
				fees.MaxFee = base.MaxFee
			}

			if fees.MaxPriorityFee == nil {
				fees.MaxPriorityFee = base.MaxPriorityFee
			}
		}
	}

	if fees.GasPrice == nil && (fees.MaxFee == nil || fees.MaxPriorityFee == nil || fees.MaxFee.Cmp(fees.MaxPriorityFee) < 0) {
		return Fees{}, fmt.Errorf("%w: EIP-1559 fees require a cap at least as large as the tip", ErrInvalidFees)
	}

	for _, fee := range []*big.Int{fees.GasPrice, fees.MaxFee, fees.MaxPriorityFee} {
		if fee != nil && (fee.Sign() < 0 || fee.BitLen() > 256) {
			return Fees{}, fmt.Errorf("%w: fee must fit uint256", ErrInvalidFees)
		}
	}

	return fees, c.checkFeeCap(fees.price())
}

func (f Fees) price() *big.Int {
	if f.GasPrice != nil {
		return f.GasPrice
	}

	return f.MaxFee
}
func (c *Client) checkFeeCap(price *big.Int) error {
	if c.cfg.Gas.MaxFee == "" {
		return nil
	}

	maxFee, _ := new(big.Int).SetString(c.cfg.Gas.MaxFee, 10)
	if price.Cmp(maxFee) > 0 {
		return fmt.Errorf("%w: wanted %s wei per gas, cap %s", ErrMaxFeeExceeded, price, maxFee)
	}

	return nil
}

func errorsIsRevert(err error) bool {
	return errors.Is(err, ErrReverted)
}
