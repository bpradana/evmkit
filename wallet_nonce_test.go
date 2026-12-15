package evmkit_test

import (
	"context"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
)

func TestRepairFillsGapAndResendsPreparedBytes(t *testing.T) {
	store := evmkit.NewMemoryJournal()
	chain := evmtest.New(t, evmkit.WithJournal(store))

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	alice, bob := chain.Account("alice"), chain.Account("bob")
	tx := evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}

	prepared, err := chain.Client().WithSigner(alice).Prepare(ctx, tx, evmkit.Nonce(1), evmkit.Key("waiting"))
	if err != nil {
		t.Fatal(err)
	}

	client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithJournal(store))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	w := client.WithSigner(alice)
	if err = w.Repair(ctx, evmkit.FillNonceGaps()); err != nil {
		t.Fatal(err)
	}

	if n, err := client.Nonce(ctx, alice.Address()); n != 2 || err != nil {
		t.Fatalf("node pending nonce = %d, %v", n, err)
	}

	p, err := w.Pending(ctx, "waiting")
	if err != nil {
		t.Fatal(err)
	}

	if hash, err := p.Hash(); hash != prepared.Hash() || err != nil {
		t.Fatalf("replayed hash = %s, %v", hash, err)
	}

	chain.Mine(1)

	if _, err = p.Wait(ctx); err != nil {
		t.Fatal(err)
	}

	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10001"))
}
