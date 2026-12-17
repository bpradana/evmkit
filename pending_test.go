package evmkit_test

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
)

func TestPendingFollowsReplacementAndCancellation(t *testing.T) {
	for _, cancelPayment := range []bool{false, true} {
		t.Run(map[bool]string{false: "speed up", true: "cancel"}[cancelPayment], func(t *testing.T) {
			chain := evmtest.New(t)

			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()

			alice, bob := chain.Account("alice"), chain.Account("bob")
			wallet := chain.Client().WithSigner(alice)

			first, firstErr := wallet.Send(ctx, evmkit.Tx{
				To:    bob.Address(),
				Value: units.Ether("2"),
			}, evmkit.Key("payout"))
			if firstErr != nil {
				t.Fatal(firstErr)
			}

			initialHash, err := first.Hash()
			if err != nil {
				t.Fatal(err)
			}

			var next *evmkit.Pending
			if cancelPayment {
				next, err = first.Cancel(ctx)
			} else {
				next, err = first.SpeedUp(ctx)
			}

			if err != nil {
				t.Fatal(err)
			}

			replacement, err := next.Hash()
			if err != nil || replacement == initialHash || next.Nonce() != first.Nonce() {
				t.Fatalf("replacement = %s, error = %v", replacement, err)
			}

			chain.Mine(1)

			receipt, err := first.Wait(ctx)
			if receipt == nil || receipt.TxHash != replacement {
				t.Fatalf("receipt = %v, error = %v", receipt, err)
			}

			if cancelPayment {
				if !errors.Is(err, evmkit.ErrReplaced) {
					t.Fatalf("cancel wait error = %v", err)
				}

				evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10000"))
			} else {
				if err != nil {
					t.Fatal(err)
				}

				evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10002"))
			}

			if _, err = next.SpeedUp(ctx); !errors.Is(err, evmkit.ErrAlreadyMined) {
				t.Fatalf("mined replacement error = %v", err)
			}

			chain.Mine(31)

			resolved, err := first.Resolve(ctx)

			want := evmkit.Executed
			if cancelPayment {
				want = evmkit.Cancelled
			}

			if err != nil || resolved != want {
				t.Fatalf("finalized result = %v, %v; want %v", resolved, err, want)
			}

			loaded, err := wallet.Pending(ctx, "payout")
			if err != nil {
				t.Fatal(err)
			}

			recovered, err := loaded.Resolve(ctx)
			if err != nil || recovered != want {
				t.Fatalf("journaled result = %v, %v; want %v", recovered, err, want)
			}
		})
	}
}

func TestPendingUnknownAndInvalidOptions(t *testing.T) {
	chain := evmtest.New(t)

	p, pErr := chain.Client().WithSigner(chain.Account("alice")).Send(t.Context(), evmkit.Tx{
		To: chain.Account("bob").Address(),
	})
	if pErr != nil {
		t.Fatal(pErr)
	}

	if _, err := p.Wait(t.Context(), evmkit.Confirmations(0)); err == nil {
		t.Fatal("zero confirmations accepted")
	}

	if _, err := p.Wait(t.Context(), evmkit.AutoSpeedUp(time.Second, nil)); err == nil {
		t.Fatal("uncapped auto speed-up accepted")
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := p.Wait(ctx); !errors.Is(err, evmkit.ErrBroadcastUnknown) || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled wait = %v", err)
	}

	if _, err := p.SpeedUp(t.Context(), evmkit.BumpMaxFee(units.Gwei(0))); !errors.Is(err, evmkit.ErrMaxFeeExceeded) {
		t.Fatalf("bump cap = %v", err)
	}
}

func TestPendingReturnsMinedRevertWithReceipt(t *testing.T) {
	chain := evmtest.New(t)
	wallet := chain.Client().WithSigner(chain.Account("alice"))

	bytecode := common.FromHex("0x6005600c60003960056000f360006000fd")

	deployment, deploymentErr := wallet.DeployCode(t.Context(), bytecode)
	if deploymentErr != nil {
		t.Fatal(deploymentErr)
	}

	chain.Mine(1)

	deployed, err := deployment.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	p, pErr := wallet.Send(t.Context(), evmkit.Tx{
		To:  deployed.ContractAddress,
		Gas: 30_000,
	}, evmkit.NoSimulate(), evmkit.NoEstimate())
	if pErr != nil {
		t.Fatal(pErr)
	}

	chain.Mine(1)

	receipt, err := p.Wait(t.Context())

	var revert *evmkit.RevertError
	if receipt == nil || receipt.Status != 0 || !errors.As(err, &revert) || revert.Simulated {
		t.Fatalf("reverted receipt = %v, error = %v", receipt, err)
	}
}

func TestFinalizedWaitSettlesPaymentInJournal(t *testing.T) {
	journal := evmkit.NewMemoryStore(1337)
	chain := evmtest.New(t, evmkit.WithStore(journal))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	w := chain.Client().WithSigner(alice)

	p, pErr := w.Send(t.Context(), evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}, evmkit.Key("finalized"))
	if pErr != nil {
		t.Fatal(pErr)
	}

	chain.Mine(65)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	if _, err := p.Wait(ctx, evmkit.UntilFinalized()); err != nil {
		t.Fatal(err)
	}

	entry, ok, err := journal.ByKey(t.Context(), alice.Address(), "finalized")
	if !ok || err != nil || entry.State != evmkit.EntryFinal {
		t.Fatalf("journal entry = %+v, exists %t, error %v", entry, ok, err)
	}

	if got, err := p.Resolve(ctx); got != evmkit.Executed || err != nil {
		t.Fatalf("outcome = %s, %v", got, err)
	}
}

func TestPreparationRejectsAnotherPaymentAtSameNonce(t *testing.T) {
	chain := evmtest.New(t)
	w := chain.Client().WithSigner(chain.Account("alice"))
	bob, carol := chain.Account("bob"), chain.Account("carol")

	payment := evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}

	signed, err := w.Prepare(t.Context(), payment, evmkit.Key("bob"))
	if err != nil {
		t.Fatal(err)
	}

	_, err = w.Prepare(t.Context(), evmkit.Tx{
		To:    carol.Address(),
		Value: units.Ether("2"),
	}, evmkit.Key("carol"), evmkit.Nonce(signed.Nonce()))
	if !errors.Is(err, evmkit.ErrNonceConflict) {
		t.Fatalf("explicit nonce conflict = %v", err)
	}

	retried, retriedErr := w.Send(t.Context(), payment, evmkit.Key("bob"))
	if retriedErr != nil {
		t.Fatal(retriedErr)
	}

	chain.Mine(1)

	if _, err = retried.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10001"))
	evmtest.AssertBalance(t, chain, carol.Address(), units.Ether("10000"))
}

func TestSpeedUpUsesCurrentBaseFee(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	w := c.WithSigner(chain.Account("alice"))

	_, err := w.Prepare(t.Context(), evmkit.Tx{
		To:             chain.Account("bob").Address(),
		MaxFee:         units.Gwei(1),
		MaxPriorityFee: units.Gwei(1),
		Gas:            21_000,
	}, evmkit.Key("low-fee"), evmkit.NoSimulate(), evmkit.NoEstimate())
	if err != nil {
		t.Fatal(err)
	}

	first, err := w.Pending(t.Context(), "low-fee")
	if err != nil {
		t.Fatal(err)
	}

	if next, err := first.SpeedUp(t.Context(), evmkit.BumpMaxFee(big.NewInt(1_500_000_000))); next != nil || !errors.Is(err, evmkit.ErrMaxFeeExceeded) {
		t.Fatalf("capped speed up = %v, %v", next, err)
	}

	next, err := first.SpeedUp(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	hash, err := next.Hash()
	if err != nil {
		t.Fatal(err)
	}

	tx, err := c.Transaction(t.Context(), hash)
	if err != nil {
		t.Fatal(err)
	}

	header, err := c.HeaderByNumber(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	tip := tx.Transaction.GasTipCap()
	cap := tx.Transaction.GasFeeCap()
	required := new(big.Int).Add(header.BaseFee, tip)
	minTip := big.NewInt(1_125_000_000)

	if cap.Cmp(required) < 0 || tip.Cmp(minTip) < 0 {
		t.Fatalf("replacement fees cap=%s tip=%s; want at least %s and %s", cap, tip, required, minTip)
	}
}

func TestWaitFindsRecentExternalWinnerAndStopsForOldWinner(t *testing.T) {
	for _, tc := range []struct {
		name   string
		blocks int
	}{
		{
			name:   "recent",
			blocks: 3,
		},
		{
			name:   "past the search window",
			blocks: 130,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chain := evmtest.New(t)
			alice := chain.Account("alice")
			wallet := chain.Client().WithSigner(alice)

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			_, err := wallet.Prepare(ctx, evmkit.Tx{
				To: chain.Account("bob").Address(),
			}, evmkit.Key("original"))
			if err != nil {
				t.Fatal(err)
			}

			original, err := wallet.Pending(ctx, "original")
			if err != nil {
				t.Fatal(err)
			}

			external, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()))
			if err != nil {
				t.Fatal(err)
			}

			defer func() {
				_ = external.Close()
			}()

			winner, winnerErr := external.WithSigner(alice).Send(ctx, evmkit.Tx{
				To: chain.Account("carol").Address(),
			})
			if winnerErr != nil {
				t.Fatal(winnerErr)
			}

			hash, err := winner.Hash()
			if err != nil || winner.Nonce() != original.Nonce() {
				t.Fatalf("external payment = %v, %v", winner, err)
			}

			chain.Mine(tc.blocks)

			receipt, err := original.Wait(ctx, evmkit.Confirmations(2))
			if !errors.Is(err, evmkit.ErrReplaced) {
				t.Fatalf("wait error = %v", err)
			}

			if tc.blocks <= 128 && (receipt == nil || receipt.TxHash != hash) {
				t.Fatalf("recent winner receipt = %v; want %s", receipt, hash)
			}

			if tc.blocks > 128 && receipt != nil {
				t.Fatalf("old winner receipt = %v; want nil", receipt)
			}
		})
	}
}

func TestCancelGasEstimateFailureKeepsOriginalAttempt(t *testing.T) {
	store := evmkit.NewMemoryStore(1337)
	failEstimate := false
	middleware := func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			if failEstimate && req.Method == "eth_estimateGas" {
				return nil, evmkit.ErrUnavailable
			}

			return next(ctx, req)
		}
	}

	chain := evmtest.New(t, evmkit.WithStore(store), evmkit.WithMiddleware(middleware), evmkit.WithRetry(0, nil))
	w := chain.Client().WithSigner(chain.Account("alice"))
	ctx := t.Context()

	original, err := w.Send(ctx, evmkit.Tx{
		To: chain.Account("bob").Address(),
	})
	if err != nil {
		t.Fatal(err)
	}

	failEstimate = true

	if cancelled, err := original.Cancel(ctx); cancelled != nil || !errors.Is(err, evmkit.ErrUnavailable) {
		t.Fatalf("cancel = %v, %v", cancelled, err)
	}

	originalHash, err := original.Hash()
	if err != nil {
		t.Fatal(err)
	}

	attempts, err := store.ByNonce(ctx, w.Address(), original.Nonce())
	if err != nil || len(attempts) != 1 || attempts[0].Hash != originalHash {
		t.Fatalf("attempts after failed estimate = %v, %v", attempts, err)
	}
}
