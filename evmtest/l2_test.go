package evmtest

import (
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
)

func TestArbitrumRecoveryGas(t *testing.T) {
	c := Arbitrum(t, 3_500)
	wallet := c.Client().WithSigner(c.Account("alice"))
	ctx := t.Context()

	pending, err := wallet.Send(ctx, evmkit.Tx{
		To: c.Account("bob").Address(),
	})
	if err != nil {
		t.Fatal(err)
	}

	replacement, err := pending.Cancel(ctx)
	if err != nil {
		t.Fatal(err)
	}

	hash, err := replacement.Hash()
	if err != nil {
		t.Fatal(err)
	}

	info, err := c.Client().Transaction(ctx, hash)
	if err != nil || info.Transaction.Gas() != 24_500 {
		t.Fatalf("rollup cancellation transaction = %v, %v", info, err)
	}
}

func TestOptimismChargesSeparateL1Fee(t *testing.T) {
	l1 := big.NewInt(1234)
	c := Optimism(t, l1)
	wallet := c.Client().WithSigner(c.Account("alice"))

	cost, err := wallet.EstimateCost(t.Context(), evmkit.Tx{
		To: c.Account("bob").Address(),
	})
	if err != nil || cost.L1.Cmp(l1) != 0 || cost.Total.Cmp(cost.Execution) <= 0 {
		t.Fatalf("rollup fee estimate = %+v, %v", cost, err)
	}
}
