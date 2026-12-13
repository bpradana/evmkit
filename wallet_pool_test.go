package evmkit_test

import (
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
)

func TestWalletPoolSpreadsNonceSequencesAndRoutesKeysStably(t *testing.T) {
	chain := evmtest.New(t)
	pool := evmkit.NewWalletPool(chain.Client(), chain.Account("alice"), chain.Account("bob"))
	recipient := chain.Account("carol").Address()
	tx := evmkit.Tx{
		To:    recipient,
		Value: units.Ether("1"),
	}

	first, second := pool.Send(t.Context(), tx), pool.Send(t.Context(), tx)
	if first.Err() != nil || second.Err() != nil || first.Nonce() != 0 || second.Nonce() != 0 {
		t.Fatalf("first = %v, second = %v", first, second)
	}

	original := pool.Send(t.Context(), tx, evmkit.Key("stable-pool-key"))
	retry := pool.Send(t.Context(), tx, evmkit.Key("stable-pool-key"))
	hash, err := original.Hash()

	other, retryErr := retry.Hash()
	if err != nil || retryErr != nil || hash != other {
		t.Fatalf("pool key hash = %s, %s, %v, %v", hash, other, err, retryErr)
	}

	if err := evmkit.NewWalletPool(chain.Client()).Send(t.Context(), tx).Err(); err == nil {
		t.Fatal("empty pool accepted send")
	}
}
