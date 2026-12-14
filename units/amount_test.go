package units

import (
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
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

func TestTokenAmountArithmetic(t *testing.T) {
	token := Token{
		Address:  common.HexToAddress("0x1234"),
		ChainID:  8453,
		Decimals: 6,
		Symbol:   "USDC",
	}

	a, err := ParseAmount("1.5", token)
	if err != nil {
		t.Fatal(err)
	}

	b, err := ParseAmount("2", token)
	if err != nil {
		t.Fatal(err)
	}

	delta, err := a.Sub(b)
	if err != nil || delta.String() != "-0.5 USDC" {
		t.Fatalf("difference = %v, %v", delta, err)
	}

	if cmp, err := a.Cmp(b); err != nil || cmp != -1 {
		t.Fatalf("comparison = %v, %v", cmp, err)
	}

	if zero, err := a.Sub(a); err != nil || !zero.IsZero() || !(Amount{}).IsZero() {
		t.Fatalf("zero = %v, %v", zero, err)
	}

	b.Token = common.HexToAddress("0x5678")

	if _, err := a.Add(b); !errors.Is(err, ErrIncompatibleAmount) {
		t.Fatalf("different token = %v", err)
	}

	b.Token = a.Token
	b.ChainID++

	if _, err := a.Cmp(b); !errors.Is(err, ErrIncompatibleAmount) {
		t.Fatalf("different chain = %v", err)
	}

	if _, err := ParseAmount("1.0000001", token); err == nil {
		t.Fatal("accepted excess precision")
	}
}
