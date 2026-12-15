package evmkit_test

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestSharedMemoryStoreCoordinatesIndependentClients(t *testing.T) {
	store := evmkit.NewMemoryStore(1337)
	chain := evmtest.New(t, evmkit.WithStore(store))

	client, err := evmkit.Dial(t.Context(), chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithStore(store))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	sender := chain.Account("alice")
	payment := evmkit.Tx{
		To:    chain.Account("bob").Address(),
		Value: big.NewInt(1),
	}
	ctx := t.Context()

	type result struct {
		tx  *types.Transaction
		err error
	}

	var wg sync.WaitGroup

	results := make([]result, 8)
	for i := range results {
		wallet := chain.Client().WithSigner(sender)
		if i%2 == 1 {
			wallet = client.WithSigner(sender)
		}

		wg.Go(func() {
			results[i].tx, results[i].err = wallet.Prepare(ctx, payment, evmkit.Key("payment"))
		})
	}

	wg.Wait()

	var hash common.Hash

	for i, result := range results {
		if result.err != nil {
			t.Fatal(result.err)
		}

		if i == 0 {
			hash = result.tx.Hash()
		}

		if result.tx.Hash() != hash || result.tx.Nonce() != 0 {
			t.Fatalf("parallel result %d assigned nonce %d, hash %s", i, result.tx.Nonce(), result.tx.Hash())
		}
	}

	wallet := client.WithSigner(sender)
	changed := payment

	changed.Value = big.NewInt(2)
	if got, err := wallet.Send(ctx, changed, evmkit.Key("payment")); got != nil || !errors.Is(err, evmkit.ErrKeyReused) {
		t.Fatalf("conflicting payment = %v, %v", got, err)
	}

	if got, err := wallet.Send(ctx, changed, evmkit.Nonce(0)); got != nil || !errors.Is(err, evmkit.ErrNonceConflict) {
		t.Fatalf("conflicting nonce = %v, %v", got, err)
	}

	pending, err := wallet.SendRaw(ctx, results[0].tx)
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(ctx)
	if err != nil || receipt.TxHash != hash {
		t.Fatalf("settlement = %v, %v", receipt, err)
	}
}

type failedStoreSigner struct {
	evmkit.Signer
	err error
}

func (s failedStoreSigner) SignTx(context.Context, *types.Transaction, *big.Int) (*types.Transaction, error) {
	return nil, s.err
}

func TestMemoryStoreReusesNonceAfterSigningFailure(t *testing.T) {
	chain := evmtest.New(t)
	ctx := t.Context()
	account := chain.Account("alice")
	tx := evmkit.Tx{
		To: chain.Account("bob").Address(),
	}
	failure := errors.New("signer unavailable")
	w := chain.Client().WithSigner(failedStoreSigner{
		Signer: account,
		err:    failure,
	})

	pending, err := w.Send(ctx, tx, evmkit.Key("sign-later"))
	if pending != nil || !errors.Is(err, failure) {
		t.Fatalf("failed signing = %v, %v", pending, err)
	}

	w = chain.Client().WithSigner(account)

	signed, err := w.Prepare(ctx, tx, evmkit.Key("sign-later"))
	if err != nil || signed.Nonce() != 0 {
		t.Fatalf("next signing = %v, %v", signed, err)
	}
}

func TestStoreRecoversRejectedBroadcast(t *testing.T) {
	store := evmkit.NewMemoryStore(1337)
	chain := evmtest.New(t, evmkit.WithStore(store))
	wallet := chain.Client().WithSigner(chain.Account("alice"))
	ctx := t.Context()

	chain.Faults(evmtest.RejectNextTransaction(evmtest.RPCFailure{
		Code:    -32000,
		Message: "insufficient funds for gas * price + value",
	}))
	tx := evmkit.Tx{
		To: chain.Account("bob").Address(),
	}

	pending, err := wallet.Send(ctx, tx, evmkit.Key("rejected"))
	if pending == nil || !errors.Is(err, evmkit.ErrInsufficientFunds) {
		t.Fatalf("rejected attempt = %v, %v", pending, err)
	}

	entry, found, err := store.ByKey(ctx, wallet.Address(), "rejected")
	if err != nil || !found || entry.State != evmkit.EntryPrepared {
		t.Fatalf("prepared attempt = %+v, %v", entry, err)
	}

	retry, err := wallet.Send(ctx, tx, evmkit.Key("rejected"))
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := retry.Wait(ctx)
	if err != nil || receipt.TxHash != entry.Hash {
		t.Fatalf("replayed receipt = %v, %v", receipt, err)
	}

	attempts, err := retry.Inspect(ctx)
	if err != nil || len(attempts) != 1 || !attempts[0].Canonical || attempts[0].Receipt.TxHash != entry.Hash {
		t.Fatalf("canonical attempt = %+v, %v", attempts, err)
	}
}
