package evmkit_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"math/big"
	"strings"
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

	first, firstErr := wallet.Send(ctx, e, evmkit.Key("invoice-1"))
	if !errors.Is(firstErr, evmkit.ErrBroadcastUnknown) {
		t.Fatalf("send error = %v; want ErrBroadcastUnknown", firstErr)
	}

	hash, _ := first.Hash()
	if hash == (common.Hash{}) {
		t.Fatal("unknown outcome must include signed hash")
	}

	replayed, replayedErr := wallet.Send(ctx, e, evmkit.Key("invoice-1"))
	if replayedErr != nil {
		t.Fatal(replayedErr)
	}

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
	if _, err := wallet.Send(ctx, e, evmkit.Key("invoice-1")); !errors.Is(err, evmkit.ErrKeyReused) {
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

			var err error

			pending[i], err = wallet.Send(t.Context(), evmkit.Tx{
				To:    bob.Address(),
				Value: units.Ether("0.1"),
			}, evmkit.Key(fmt.Sprintf("p-%d", i)))
			if err != nil {
				t.Error(err)
			}
		})
	}

	group.Wait()

	used := make(map[uint64]bool)

	for _, p := range pending {
		if p == nil {
			t.Fatal("missing pending transaction")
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
		p, pErr := wallet.Send(t.Context(), evmkit.Tx{
			To:    bob.Address(),
			Value: units.Ether("1"),
		})
		if pErr != nil {
			t.Fatal(pErr)
		}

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

	p, pErr := chain.Client().WithSigner(alice).Send(ctx, evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("2"),
	})
	if !errors.Is(pErr, evmkit.ErrBroadcastUnknown) {
		t.Fatal(pErr)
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

	pending, err := wallet.Send(ctx, evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}, evmkit.Key("invoice-42"))
	if err != nil {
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
				_, err := wallet.Send(ctx, evmkit.Tx{})
				return err
			},
			want: evmkit.ErrMissingRecipient,
		},
		{
			name: "negative transfer",
			call: func() error {
				_, err := wallet.Send(ctx, evmkit.Tx{
					To:    bob.Address(),
					Value: big.NewInt(-1),
				})

				return err
			},
		},
		{
			name: "empty deployment",
			call: func() error {
				_, err := wallet.DeployCode(ctx, nil)
				return err
			},
		},
		{
			name: "nonce overflow",
			call: func() error {
				_, err := wallet.Send(ctx, evmkit.Tx{
					To: bob.Address(),
				}, evmkit.Nonce(math.MaxUint64))

				return err
			},
		},
		{
			name: "wallet without signer",
			call: func() error {
				_, err := client.WithSigner(nil).Send(ctx, evmkit.Tx{
					To: bob.Address(),
				})

				return err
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
	if _, err := wallet.Send(ctx, noFunds, evmkit.NoSimulate(), evmkit.NoEstimate()); !errors.Is(err, evmkit.ErrInsufficientFunds) {
		t.Fatalf("insufficient funds = %v", err)
	}
}

func BenchmarkPrepareWallet(b *testing.B) {
	chain := evmtest.New(b)
	wallet := chain.Client().WithSigner(chain.Account("alice"))
	tx := evmkit.Tx{
		To:       chain.Account("bob").Address(),
		Gas:      21_000,
		GasPrice: units.Gwei(2),
	}
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if _, err := wallet.Prepare(ctx, tx, evmkit.NoSimulate()); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDialWallet(b *testing.B) {
	chain := evmtest.New(b)
	ctx := b.Context()
	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()))
		if err != nil {
			b.Fatal(err)
		}

		if err := client.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJournalKeyLookup(b *testing.B) {
	chain := evmtest.New(b)
	wallet := chain.Client().WithSigner(chain.Account("alice"))
	ctx := b.Context()
	tx := evmkit.Tx{
		To:       chain.Account("bob").Address(),
		Gas:      21_000,
		GasPrice: units.Gwei(2),
	}

	if _, err := wallet.Prepare(ctx, tx, evmkit.Key("existing"), evmkit.NoSimulate()); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if _, err := wallet.Pending(ctx, "existing"); err != nil {
			b.Fatal(err)
		}
	}
}

func TestStrictWalletKeysAndRecoverableError(t *testing.T) {
	chain := evmtest.New(t, evmkit.WithRequireKeys())
	wallet := chain.Client().WithSigner(chain.Account("alice"))
	ctx := t.Context()
	tx := evmkit.Tx{
		To: chain.Account("bob").Address(),
	}

	if p, err := wallet.Send(ctx, tx); p != nil || !errors.Is(err, evmkit.ErrMissingKey) || !evmkit.UserFault(err) {
		t.Fatalf("unkeyed send = %v, %v", p, err)
	}

	signed, err := wallet.Prepare(ctx, tx, evmkit.Key("prepare"))
	if err != nil {
		t.Fatal(err)
	}

	chain.DropNextReply()

	_, err = wallet.SendRaw(ctx, signed)

	var failure *evmkit.SubmissionError
	if !errors.As(err, &failure) || !evmkit.Uncertain(err) || evmkit.Retryable(err) || failure.Attempt == nil {
		t.Fatalf("recovery error = %v", err)
	}

	hash, _ := failure.Attempt.Hash()
	if hash != signed.Hash() {
		t.Fatalf("recovery hash = %s, want %s", hash, signed.Hash())
	}

	chain.Mine(1)

	if _, err := failure.Attempt.Wait(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestVolatileJournalWarningOncePerLiveClient(t *testing.T) {
	var output bytes.Buffer

	chain := evmtest.New(t, evmkit.WithLogger(slog.New(slog.NewTextHandler(&output, nil))))
	chain.Client().WithSigner(nil)

	if strings.Contains(output.String(), "journal is in memory") {
		t.Fatal("warning without a signer")
	}

	chain.Client().WithSigner(chain.Account("alice"))
	chain.Client().WithSigner(chain.Account("bob"))

	if count := strings.Count(output.String(), "journal is in memory"); count != 1 {
		t.Fatalf("got %d warnings: %s", count, output.String())
	}
}
