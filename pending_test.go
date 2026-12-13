package evmkit_test

import (
	"context"
	"errors"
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
			first := wallet.Send(ctx, evmkit.Tx{
				To:    bob.Address(),
				Value: units.Ether("2"),
			}, evmkit.Key("payout"))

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
		})
	}
}

func TestPendingUnknownAndInvalidOptions(t *testing.T) {
	chain := evmtest.New(t)

	p := chain.Client().WithSigner(chain.Account("alice")).Send(t.Context(), evmkit.Tx{
		To: chain.Account("bob").Address(),
	})
	if err := p.Err(); err != nil {
		t.Fatal(err)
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

	deployment := wallet.Deploy(t.Context(), bytecode)
	if err := deployment.Err(); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	deployed, err := deployment.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	p := wallet.Send(t.Context(), evmkit.Tx{
		To:  deployed.ContractAddress,
		Gas: 30_000,
	}, evmkit.NoSimulate(), evmkit.NoEstimate())

	if err = p.Err(); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := p.Wait(t.Context())

	var revert *evmkit.RevertError
	if receipt == nil || receipt.Status != 0 || !errors.As(err, &revert) || revert.Simulated {
		t.Fatalf("reverted receipt = %v, error = %v", receipt, err)
	}
}

func TestFinalizedWaitSettlesPaymentInJournal(t *testing.T) {
	journal := evmkit.NewMemoryJournal()
	chain := evmtest.New(t, evmkit.WithJournal(journal))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	w := chain.Client().WithSigner(alice)
	p := w.Send(t.Context(), evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}, evmkit.Key("finalized"))

	if err := p.Err(); err != nil {
		t.Fatal(err)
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
