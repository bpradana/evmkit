package evmkit_test

import (
	"context"
	"errors"
	"testing"
	"time"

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

	first, firstErr := pool.Send(t.Context(), tx)

	second, secondErr := pool.Send(t.Context(), tx)
	if firstErr != nil || secondErr != nil || first.Nonce() != 0 || second.Nonce() != 0 {
		t.Fatalf("first = %v, second = %v", first, second)
	}

	original, originalErr := pool.Send(t.Context(), tx, evmkit.Key("stable-pool-key"))
	if originalErr != nil {
		t.Fatal(originalErr)
	}

	retry, retryErr := pool.Send(t.Context(), tx, evmkit.Key("stable-pool-key"))
	if retryErr != nil {
		t.Fatal(retryErr)
	}

	hash, err := original.Hash()

	other, retryErr := retry.Hash()
	if err != nil || retryErr != nil || hash != other {
		t.Fatalf("pool key hash = %s, %s, %v, %v", hash, other, err, retryErr)
	}

	if _, err := evmkit.NewWalletPool(chain.Client()).Send(t.Context(), tx); err == nil {
		t.Fatal("empty pool accepted send")
	}
}

func TestWalletPoolRetriesAfterReorderAndResize(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	alice, bob, carol := chain.Account("alice"), chain.Account("bob"), chain.Account("carol")

	tx := evmkit.Tx{
		To:    carol.Address(),
		Value: units.Ether("1"),
	}
	key := evmkit.Key("resized-pool")

	original, originalErr := evmkit.NewWalletPool(client, alice, bob).Send(t.Context(), tx, key)
	if originalErr != nil {
		t.Fatal(originalErr)
	}

	hash, err := original.Hash()
	if err != nil {
		t.Fatal(err)
	}

	for _, pool := range []*evmkit.WalletPool{
		evmkit.NewWalletPool(client, bob, alice),
		evmkit.NewWalletPool(client, carol, bob, alice),
		evmkit.NewWalletPool(client, bob, carol, alice, alice),
	} {
		pending, err := pool.Send(t.Context(), tx, key)
		if err != nil {
			t.Fatal(err)
		}

		got, err := pending.Hash()
		if err != nil || got != hash {
			t.Fatalf("retried hash = %s, %v; want %s", got, err, hash)
		}

		changed := tx

		changed.Value = units.Ether("2")
		if _, err = pool.Send(t.Context(), changed, key); !errors.Is(err, evmkit.ErrKeyReused) {
			t.Fatalf("changed payment error = %v", err)
		}
	}

	chain.Mine(1)
	evmtest.AssertBalance(t, chain, carol.Address(), units.Ether("10001"))
}

func TestWalletPoolRejectsAmbiguousJournalOwner(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	alice, bob, carol := chain.Account("alice"), chain.Account("bob"), chain.Account("carol")

	tx := evmkit.Tx{
		To: carol.Address(),
	}
	key := evmkit.Key("colliding-key")

	for _, signer := range []evmkit.Signer{alice, bob} {
		if _, err := client.WithSigner(signer).Send(t.Context(), tx, key); err != nil {
			t.Fatal(err)
		}
	}

	pool := evmkit.NewWalletPool(client, alice, bob, carol)
	if _, err := pool.Send(t.Context(), tx, key); !errors.Is(err, evmkit.ErrKeyReused) || !errors.Is(err, evmkit.ErrJournal) {
		t.Fatalf("ambiguous key error = %v", err)
	}
}

func TestWalletPoolsCoordinateConcurrentNewKeys(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	alice, bob, carol := chain.Account("alice"), chain.Account("bob"), chain.Account("carol")
	pools := []*evmkit.WalletPool{
		evmkit.NewWalletPool(c, alice, bob),
		evmkit.NewWalletPool(c, bob, alice),
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	tx := evmkit.Tx{
		To:    carol.Address(),
		Value: units.Ether("1"),
	}

	start := make(chan struct{})
	results := make(chan *evmkit.Pending, len(pools))

	for _, pool := range pools {
		go func() {
			<-start

			pending, err := pool.Send(ctx, tx, evmkit.Key("simultaneous-retry"))
			if err != nil {
				t.Error(err)
			}

			results <- pending
		}()
	}

	close(start)

	first, second := <-results, <-results
	if first == nil || second == nil {
		t.Fatal("missing pooled transaction")
	}

	original, err := first.Hash()
	if err != nil {
		t.Fatal(err)
	}

	retry, err := second.Hash()
	if err != nil || retry != original {
		t.Fatalf("concurrent retry hash = %s, %v; want %s", retry, err, original)
	}

	chain.Mine(1)
	evmtest.AssertBalance(t, chain, carol.Address(), units.Ether("10001"))
}
