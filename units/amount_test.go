package units

import (
	"errors"
	"math/big"
	"testing"
)

func TestAmountAdd(t *testing.T) {
	a := Amount{
		Value:    big.NewInt(1_500_000),
		Decimals: 6,
		Symbol:   "USDC",
	}
	if got := a.String(); got != "1.5 USDC" {
		t.Fatal(got)
	}

	sum, err := a.Add(a)
	if err != nil || sum.String() != "3 USDC" {
		t.Fatalf("sum = %v, %v", sum, err)
	}

	sum.Value.SetInt64(0)

	if a.Value.Int64() != 1_500_000 {
		t.Fatal("sum aliases the operand")
	}

	for _, b := range []Amount{
		{
			Decimals: 18,
			Symbol:   "USDC",
		},
		{
			Decimals: 6,
			Symbol:   "USDT",
		},
	} {
		if _, err := a.Add(b); !errors.Is(err, ErrIncompatibleAmount) {
			t.Fatalf("adding %v returned %v", b, err)
		}
	}

	var zero Amount
	if zero.String() != "0" {
		t.Fatal(zero)
	}
}
