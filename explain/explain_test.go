package explain

import (
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
)

func TestExplainNativeTransfer(t *testing.T) {
	chain := evmtest.New(t)
	ctx := t.Context()
	client := chain.Client()
	to := chain.Account("bob").Address()

	pending, err := client.WithSigner(chain.Account("alice")).Send(ctx, evmkit.Tx{
		To:    to,
		Value: big.NewInt(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	hash, err := pending.Hash()
	if err != nil {
		t.Fatal(err)
	}

	p, err := Explain(ctx, client, hash, Options{})
	if err != nil || p.Status != "pending" {
		t.Fatalf("pending = %+v, %v", p, err)
	}

	chain.Mine(1)

	r, err := Explain(ctx, client, hash, Options{
		Trace: true,
	})
	if err != nil || r.Status != "succeeded" || r.Gas.ExecutionFee == "" || len(r.Movements) != 1 || len(r.Limitations) == 0 {
		t.Fatalf("mined = %+v, %v", r, err)
	}

	missing, err := Explain(ctx, client, common.Hash{1}, Options{})
	if err != nil || missing.Status != "not_observed" {
		t.Fatalf("missing = %+v, %v", missing, err)
	}
}
