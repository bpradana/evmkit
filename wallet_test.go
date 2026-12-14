package evmkit_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"math/big"
	"sync"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
)

func TestSendAndRecoverLostReply(t *testing.T) {
	chain := evmtest.New(t)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := chain.Client().WithSigner(alice)
	e := evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}

	chain.Faults(evmtest.TimeoutAfterAccept())

	first := wallet.Send(ctx, e, evmkit.Key("invoice-1"))
	if !errors.Is(first.Err(), evmkit.ErrBroadcastUnknown) {
		t.Fatalf("send error = %v; want ErrBroadcastUnknown", first.Err())
	}

	hash, _ := first.Hash()
	if hash == (common.Hash{}) {
		t.Fatal("unknown outcome must include signed hash")
	}

	replayed := wallet.Send(ctx, e, evmkit.Key("invoice-1"))

	got, err := replayed.Hash()
	if err != nil || got != hash {
		t.Fatalf("replayed hash = %s, %v; want %s", got, err, hash)
	}

	chain.Mine(1)

	receipt, err := replayed.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if receipt.TxHash != hash || receipt.Status != 1 {
		t.Fatalf("unexpected receipt: %+v", receipt)
	}

	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10001"))

	e.Value = units.Ether("2")
	if err := wallet.Send(ctx, e, evmkit.Key("invoice-1")).Err(); !errors.Is(err, evmkit.ErrKeyReused) {
		t.Fatalf("key conflict = %v", err)
	}
}

func TestConcurrentWalletsShareNonceAllocation(t *testing.T) {
	chain := evmtest.New(t)
	alice, bob := chain.Account("alice"), chain.Account("bob")

	const count = 6

	pending := make([]*evmkit.Pending, count)

	var group sync.WaitGroup
	for i := range pending {
		group.Go(func() {
			wallet := chain.Client().WithSigner(alice)
			pending[i] = wallet.Send(t.Context(), evmkit.Tx{
				To:    bob.Address(),
				Value: units.Ether("0.1"),
			}, evmkit.Key(fmt.Sprintf("p-%d", i)))
		})
	}

	group.Wait()

	used := make(map[uint64]bool)

	for _, p := range pending {
		if err := p.Err(); err != nil {
			t.Fatal(err)
		}

		n := p.Nonce()
		if used[n] || n >= count {
			t.Fatalf("unexpected nonce %d", n)
		}

		used[n] = true
	}

	chain.Mine(1)

	for _, p := range pending {
		if _, err := p.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10000.6"))
}

func TestDryRunKeepsNonce(t *testing.T) {
	chain := evmtest.New(t, evmkit.WithDryRun())
	alice, bob := chain.Account("alice"), chain.Account("bob")

	wallet := chain.Client().WithSigner(alice)
	for range 2 {
		p := wallet.Send(t.Context(), evmkit.Tx{
			To:    bob.Address(),
			Value: units.Ether("1"),
		})

		r, err := p.Wait(t.Context())
		if err != nil || !r.DryRun || p.Nonce() != 0 {
			t.Fatalf("dry run = %v, nonce %d, %v", r, p.Nonce(), err)
		}
	}

	chain.Mine(1)
	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10000"))
}

func TestDroppedBroadcastIsReplayed(t *testing.T) {
	chain := evmtest.New(t)
	alice, bob := chain.Account("alice"), chain.Account("bob")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	chain.Faults(evmtest.DropNextBroadcast())

	p := chain.Client().WithSigner(alice).Send(ctx, evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("2"),
	})
	if !errors.Is(p.Err(), evmkit.ErrBroadcastUnknown) {
		t.Fatal(p.Err())
	}

	result := make(chan error, 1)

	go func() {
		_, err := p.Wait(ctx)
		result <- err
	}()

	for {
		select {
		case err := <-result:
			if err != nil {
				t.Fatal(err)
			}

			evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10002"))

			return
		case <-time.After(40 * time.Millisecond):
			chain.Mine(1)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func ExampleWallet_Send() {
	ctx := context.Background()

	chain, err := evmtest.Open(ctx)
	if err != nil {
		panic(err)
	}
	defer func() {
		_ = chain.Close()
	}()

	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := chain.Client().WithSigner(alice)

	pending := wallet.Send(ctx, evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}, evmkit.Key("invoice-42"))
	if err = pending.Err(); err != nil {
		panic(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(ctx)
	if err != nil {
		panic(err)
	}

	fmt.Println(receipt.Status)
	// Output: 1
}

func TestWalletDeploymentAndSimulationValidation(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := client.WithSigner(alice)
	ctx := t.Context()

	for _, tc := range []struct {
		name string
		call func() error
		want error
	}{
		{
			name: "missing recipient",
			call: func() error {
				return wallet.Send(ctx, evmkit.Tx{}).Err()
			},
			want: evmkit.ErrMissingRecipient,
		},
		{
			name: "negative transfer",
			call: func() error {
				return wallet.Send(ctx, evmkit.Tx{
					To:    bob.Address(),
					Value: big.NewInt(-1),
				}).Err()
			},
		},
		{
			name: "empty deployment",
			call: func() error {
				return wallet.DeployCode(ctx, nil).Err()
			},
		},
		{
			name: "wrong legacy constructor type",
			call: func() error {
				return wallet.Deploy(ctx, []byte{0x00}, 1).Err()
			},
		},
		{
			name: "broadcast within SQL transaction",
			call: func() error {
				return wallet.Send(ctx, evmkit.Tx{
					To: bob.Address(),
				}, evmkit.InTx(new(sql.Tx))).Err()
			},
		},
		{
			name: "nonce overflow",
			call: func() error {
				return wallet.Send(ctx, evmkit.Tx{
					To: bob.Address(),
				}, evmkit.Nonce(math.MaxUint64)).Err()
			},
		},
		{
			name: "wallet without signer",
			call: func() error {
				return client.WithSigner(nil).Send(ctx, evmkit.Tx{
					To: bob.Address(),
				}).Err()
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}

	tx := evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}

	cost, err := wallet.EstimateCost(ctx, tx)
	if err != nil || cost.Gas != 25200 || cost.Total.Sign() <= 0 {
		t.Fatalf("estimate = %+v, %v", cost, err)
	}

	simulation, err := wallet.Simulate(ctx, tx)
	if err != nil || simulation.GasUsed != 21000 {
		t.Fatalf("simulation = %+v, %v", simulation, err)
	}

	noFunds := evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("100000"),
		Gas:   21000,
	}
	if err := wallet.Send(ctx, noFunds, evmkit.NoSimulate(), evmkit.NoEstimate()).Err(); !errors.Is(err, evmkit.ErrInsufficientFunds) {
		t.Fatalf("insufficient funds = %v", err)
	}
}
