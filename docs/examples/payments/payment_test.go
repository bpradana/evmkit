package payments

import (
	"errors"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
)

func TestRecoverPayment(t *testing.T) {
	chain := evmtest.New(t)
	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := chain.Client().WithSigner(alice)
	amount := units.Ether("2")

	const paymentID = "invoice-1042"

	chain.Faults(evmtest.TimeoutAfterAccept())

	first, err := Submit(t.Context(), wallet, paymentID, bob.Address(), amount)
	if !errors.Is(err, evmkit.ErrBroadcastUnknown) {
		t.Fatalf("expected an uncertain broadcast, got %v", err)
	}

	firstHash, _ := first.Hash()

	retry, err := Submit(t.Context(), wallet, paymentID, bob.Address(), amount)
	if err != nil {
		t.Fatal(err)
	}

	retryHash, err := retry.Hash()
	if err != nil || firstHash != retryHash {
		t.Fatalf("retry hash = %s, expected %s, error = %v", retryHash, firstHash, err)
	}

	chain.Mine(1)

	receipt, err := retry.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if receipt.TxHash != firstHash {
		t.Fatalf("receipt hash = %s, expected %s", receipt.TxHash, firstHash)
	}

	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10002"))
}
