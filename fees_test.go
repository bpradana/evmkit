package evmkit

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/core/types"
)

type feeStub struct {
	header *types.Header
	price  *big.Int
	tip    *big.Int
	err    error
}

func (s feeStub) HeaderByNumber(context.Context, *big.Int) (*types.Header, error) {
	return s.header, s.err
}
func (s feeStub) SuggestGasPrice(context.Context) (*big.Int, error) {
	return s.price, s.err
}
func (s feeStub) SuggestGasTipCap(context.Context) (*big.Int, error) {
	return s.tip, s.err
}

func TestAutoFeesSelectsFeeMarket(t *testing.T) {
	source := feeStub{
		header: &types.Header{},
		price:  big.NewInt(5),
		tip:    big.NewInt(3),
	}

	legacy, err := AutoFees().Fees(t.Context(), source, &Tx{})
	if err != nil || legacy.GasPrice.Int64() != 5 || legacy.MaxFee != nil {
		t.Fatalf("legacy = %+v, %v", legacy, err)
	}

	source.header.BaseFee = big.NewInt(10)

	fees, err := AutoFees().Fees(t.Context(), source, &Tx{})
	if err != nil || fees.MaxFee.Int64() != 23 || fees.MaxPriorityFee.Int64() != 3 || source.header.BaseFee.Int64() != 10 {
		t.Fatalf("dynamic fees = %+v, %v", fees, err)
	}
}

func TestFeeValidationAndCap(t *testing.T) {
	c := clientFor(t, func(context.Context, string, wireRequest) (any, error) {
		return nil, errors.New("unexpected RPC")
	}, WithMaxFee(big.NewInt(20)))
	for _, v := range []Tx{
		{
			GasPrice: big.NewInt(-1),
		},
		{
			GasPrice: big.NewInt(1),
			MaxFee:   big.NewInt(1),
		},
		{
			MaxFee:         big.NewInt(1),
			MaxPriorityFee: big.NewInt(2),
		},
	} {
		if _, err := c.fees(t.Context(), v, txOptions{}); err == nil {
			t.Errorf("invalid fees accepted: %+v", v)
		}
	}

	for _, v := range []Tx{{
		GasPrice: big.NewInt(21),
	}, {
		MaxFee:         big.NewInt(21),
		MaxPriorityFee: big.NewInt(1),
	}} {
		if _, err := c.fees(t.Context(), v, txOptions{}); !errors.Is(err, ErrMaxFeeExceeded) {
			t.Fatalf("cap error = %v", err)
		}
	}

	if got := median([]*big.Int{big.NewInt(8), big.NewInt(2), big.NewInt(4)}); got.Int64() != 4 {
		t.Fatalf("median = %s", got)
	}
}
