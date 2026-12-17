package evmtest

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/bpradana/evmkit/units"
)

func TestChainAccountsGenesisAndTime(t *testing.T) {
	c := New(t)
	alice := c.Account("alice")
	AssertBalance(t, c, alice.Address(), units.Ether("10000"))
	newAccount := c.Account("new-account")
	AssertBalance(t, c, newAccount.Address(), units.Ether("10000"))

	if again := c.Account("new-account"); again.Address() != newAccount.Address() {
		t.Fatal("account changed")
	}

	initial := c.Snapshot()

	header, err := c.Client().HeaderByNumber(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}

	c.Warp(2 * time.Hour)

	later, err := c.Client().HeaderByNumber(t.Context(), nil)
	if err != nil || later.Time < header.Time+uint64((2*time.Hour)/time.Second) || c.Snapshot() == initial {
		t.Fatalf("warp header = %+v, %v", later, err)
	}
}

func TestDeterministicAccountsOnIndependentChains(t *testing.T) {
	a, b := New(t), New(t)
	if a.Account("alice").Address() != b.Account("alice").Address() {
		t.Fatal("test accounts are not deterministic")
	}

	a.Mine(2)

	an, err := a.Client().BlockNumber(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	bn, err := b.Client().BlockNumber(t.Context())
	if err != nil || an != 2 || bn != 0 {
		t.Fatalf("heights = %d, %d, %v", an, bn, err)
	}
}

func ExampleOpen() {
	ctx := context.Background()

	chain, err := Open(ctx)
	if err != nil {
		panic(err)
	}
	defer func() {
		_ = chain.Close()
	}()

	alice := chain.Account("alice")

	balance, err := chain.Client().Balance(ctx, alice.Address())
	if err != nil {
		panic(err)
	}

	fmt.Println(units.FormatEther(balance))
	// Output: 10000
}

func TestStallMiningAndReorg(t *testing.T) {
	c := New(t)
	c.Mine(2)
	original := c.Snapshot()

	resume := c.StallMining()
	c.Mine(1)

	if c.Snapshot() != original {
		t.Fatal("mined during a stall")
	}

	resume()
	resume()
	c.Reorg(1)

	head, err := c.Client().BlockNumber(t.Context())
	if err != nil || head != 3 {
		t.Fatalf("replacement height = %d, %v", head, err)
	}

	oldHeight, err := c.Client().HeaderByNumber(t.Context(), big.NewInt(2))
	if err != nil || oldHeight.Hash() == original {
		t.Fatalf("old tip was not replaced: %v", err)
	}
}
