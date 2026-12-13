package dryrun

import (
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
)

func TestPreviewLeavesStateUnchanged(t *testing.T) {
	chain := evmtest.New(t, evmkit.WithDryRun())
	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := chain.Client().WithSigner(alice)

	receipt, err := Preview(t.Context(), wallet, evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if !receipt.DryRun || receipt.BlockNumber != nil {
		t.Fatalf("expected a synthetic receipt, got %+v", receipt)
	}

	chain.Mine(1)
	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10000"))

	nonce, err := chain.Client().Nonce(t.Context(), alice.Address())
	if err != nil || nonce != 0 {
		t.Fatalf("pending nonce = %d, error = %v", nonce, err)
	}
}

func TestPreviewRequiresDryRunMode(t *testing.T) {
	chain := evmtest.New(t)
	wallet := chain.Client().WithSigner(chain.Account("alice"))

	if _, err := Preview(t.Context(), wallet, evmkit.Tx{}); err == nil {
		t.Fatal("preview accepted a live-mode wallet")
	}
}
