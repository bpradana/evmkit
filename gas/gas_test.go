package gas

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
)

func TestFixedCopiesPriceAndCappedRejectsExcess(t *testing.T) {
	amount := big.NewInt(10)
	fixed := Fixed(amount)
	amount.SetInt64(99)

	got, err := fixed.Fees(t.Context(), nil, nil)
	if err != nil || got.GasPrice.Int64() != 10 {
		t.Fatalf("fixed = %+v, %v", got, err)
	}

	got.GasPrice.SetInt64(100)

	if got, err := Capped(big.NewInt(10), fixed).Fees(t.Context(), nil, nil); err != nil || got.GasPrice.Int64() != 10 {
		t.Fatalf("equal cap = %+v, %v", got, err)
	}

	if _, err := Capped(big.NewInt(9), fixed).Fees(t.Context(), nil, nil); !errors.Is(err, evmkit.ErrMaxFeeExceeded) {
		t.Fatalf("fee cap = %v", err)
	}

	if _, err := Fixed(nil).Fees(t.Context(), nil, nil); err == nil {
		t.Fatal("nil price accepted")
	}
}

func TestPercentileValidatesInputsAndCapsWithBaseFee(t *testing.T) {
	for _, percent := range []float64{-1, 101} {
		if _, err := Percentile(percent).Fees(context.Background(), nil, nil); err == nil {
			t.Errorf("accepted percentile %f", percent)
		}
	}

	chain := evmtest.New(t)

	source := chain.Client()
	if _, err := Percentile(50).Fees(t.Context(), source, &evmkit.Tx{}); err == nil {
		t.Fatal("fake simulator does not implement fee history")
	}

	fees, err := Auto().Fees(t.Context(), source, &evmkit.Tx{})
	if err != nil || fees.MaxFee.Cmp(fees.MaxPriorityFee) <= 0 {
		t.Fatalf("automatic EIP-1559 fees = %+v, %v", fees, err)
	}
}
