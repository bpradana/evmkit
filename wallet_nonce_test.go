package evmkit_test

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"encoding/json"
	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestRepairFillsGapAndResendsPreparedBytes(t *testing.T) {
	store := &nonceCheckingStore{
		MemoryJournal: evmkit.NewMemoryStore(1337),
	}
	chain := evmtest.New(t, evmkit.WithStore(store))

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	alice, bob := chain.Account("alice"), chain.Account("bob")
	to := bob.Address()

	prepared, err := alice.SignTx(ctx, types.NewTx(&types.LegacyTx{
		To:       &to,
		Nonce:    1,
		Value:    units.Ether("1"),
		Gas:      21_000,
		GasPrice: units.Gwei(2),
	}), big.NewInt(1337))
	if err != nil {
		t.Fatal(err)
	}

	signed, err := prepared.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}

	if err := store.Put(ctx, evmkit.Entry{
		ChainID: 1337,
		From:    alice.Address(),
		Nonce:   1,
		Key:     "waiting",
		Hash:    prepared.Hash(),
		Signed:  signed,
		State:   evmkit.EntryPrepared,
	}); err != nil {
		t.Fatal(err)
	}

	// A rollup may return an estimate above intrinsic gas for an empty self-transfer.
	middleware := func(next evmkit.Handler) evmkit.Handler {
		next = store.checkNonce(t, next)

		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			if req.Method == "eth_estimateGas" {
				if store.preparing.Load() {
					t.Error("gas estimation ran inside Store.Update")
				}

				return &evmkit.Response{
					Result: json.RawMessage(`"0x88b8"`),
				}, nil
			}

			return next(ctx, req)
		}
	}

	client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithStore(store), evmkit.WithMiddleware(middleware))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	w := client.WithSigner(alice)
	if err := w.Repair(ctx); !errors.Is(err, evmkit.ErrNonceConflict) {
		t.Fatalf("repair without gap authorization = %v", err)
	}

	if n, err := client.Nonce(ctx, alice.Address()); n != 0 || err != nil {
		t.Fatalf("node pending nonce before authorized repair = %d, %v", n, err)
	}

	if err = w.Repair(ctx, evmkit.FillNonceGaps()); err != nil {
		t.Fatal(err)
	}

	gap, err := store.ByNonce(ctx, alice.Address(), 0)
	if err != nil || len(gap) != 1 {
		t.Fatalf("gap entries = %d, %v", len(gap), err)
	}

	var fill types.Transaction
	if err := fill.UnmarshalBinary(gap[0].Signed); err != nil {
		t.Fatal(err)
	}

	if fill.Gas() != 35_000 || fill.To() == nil || *fill.To() != alice.Address() || fill.Value().Sign() != 0 {
		t.Fatalf("unexpected gap fill transaction: gas=%d to=%v value=%s", fill.Gas(), fill.To(), fill.Value())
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
