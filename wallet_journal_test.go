package evmkit_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"sync/atomic"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type failingJournal struct {
	*evmkit.MemoryJournal
	failed atomic.Bool
}

func (j *failingJournal) Update(ctx context.Context, from common.Address, fn func(evmkit.AccountStore) (evmkit.Entry, error)) (evmkit.Entry, error) {
	return j.MemoryJournal.Update(ctx, from, func(account evmkit.AccountStore) (evmkit.Entry, error) {
		entry, err := fn(account)
		if err != nil {
			return evmkit.Entry{}, err
		}

		if !j.failed.Swap(true) {
			return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, errors.New("durable write interrupted"))
		}

		return entry, nil
	})
}

func TestFailedJournalWritePreventsBroadcast(t *testing.T) {
	j := &failingJournal{
		MemoryJournal: evmkit.NewMemoryStore(1337),
	}
	chain := evmtest.New(t, evmkit.WithStore(j))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	w := chain.Client().WithSigner(alice)
	payment := evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("3"),
	}
	p, pErr := w.Send(t.Context(), payment, evmkit.Key("durable"))

	if p != nil || !errors.Is(pErr, evmkit.ErrJournal) {
		t.Fatalf("pre-broadcast failure = %v, %v", p, pErr)
	}

	if n, err := chain.Client().Nonce(t.Context(), alice.Address()); n != 0 || err != nil {
		t.Fatalf("node pending nonce = %d, %v", n, err)
	}

	p, err := w.Send(t.Context(), payment, evmkit.Key("durable"))
	if err != nil {
		t.Fatal(err)
	}

	if p.Nonce() != 0 {
		t.Fatalf("retry nonce = %d", p.Nonce())
	}

	chain.Mine(1)

	if _, err = p.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}

	evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10003"))
}

func TestSendRawRejectsWrongChainAndCanLoadPrepared(t *testing.T) {
	chain := evmtest.New(t)
	a, b := chain.Account("alice"), chain.Account("bob")
	w := chain.Client().WithSigner(a)

	signed, err := w.Prepare(t.Context(), evmkit.Tx{
		To: b.Address(),
	}, evmkit.Key("prepared"))
	if err != nil {
		t.Fatal(err)
	}

	p, err := w.Pending(t.Context(), "prepared")
	if err != nil {
		t.Fatal(err)
	}

	hash, err := p.Hash()
	if err != nil || hash != signed.Hash() {
		t.Fatalf("loaded = %s, %v", hash, err)
	}

	wrong := chain.Client().WithSigner(b)
	if _, err := wrong.SendRaw(t.Context(), signed); err == nil {
		t.Fatal("accepted signed bytes from the wrong sender")
	}

	if _, err := w.Pending(t.Context(), "missing"); !errors.Is(err, evmkit.ErrNotFound) {
		t.Fatalf("missing payment error = %v", err)
	}
}

func TestBroadcastAllSendsIdenticalSignedBytes(t *testing.T) {
	chain := evmtest.New(t)
	original := chain.Transport()

	var sent []string

	transport := recordingBroadcasts{
		Transport: original,
		set: func(s string) {
			sent = append(sent, s)
		},
	}

	client, err := evmkit.New(t.Context(), evmkit.WithRPC(
		"http://provider-one.invalid",
		"http://provider-two.invalid",
	), evmkit.WithTransport(transport))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	a, b := chain.Account("alice"), chain.Account("bob")

	_, pErr := client.WithSigner(a).Send(t.Context(), evmkit.Tx{
		To:    b.Address(),
		Value: units.Ether("1"),
	}, evmkit.BroadcastAll())
	if pErr != nil {
		t.Fatal(pErr)
	}

	if len(sent) != 2 || sent[0] != sent[1] {
		t.Fatalf("provider submissions = %v", sent)
	}

	chain.Mine(1)
	evmtest.AssertBalance(t, chain, b.Address(), units.Ether("10001"))
}

type recordingBroadcasts struct {
	evmkit.Transport
	set func(string)
}

func (r recordingBroadcasts) RoundTrip(ctx context.Context, endpoint string, body []byte) ([]byte, error) {
	var request struct {
		Method string
		Params []string
	}

	if json.Unmarshal(body, &request) == nil && request.Method == "eth_sendRawTransaction" {
		r.set(request.Params[0])
	}

	return r.Transport.RoundTrip(ctx, endpoint, body)
}

type nonceCheckingStore struct {
	*evmkit.MemoryJournal
	preparing atomic.Bool
}

func (s *nonceCheckingStore) Update(ctx context.Context, from common.Address, prepare func(evmkit.AccountStore) (evmkit.Entry, error)) (evmkit.Entry, error) {
	return s.MemoryJournal.Update(ctx, from, func(account evmkit.AccountStore) (evmkit.Entry, error) {
		s.preparing.Store(true)
		defer s.preparing.Store(false)

		return prepare(account)
	})
}

func (s *nonceCheckingStore) checkNonce(t *testing.T, next evmkit.Handler) evmkit.Handler {
	return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
		if req.Method == "eth_getTransactionCount" && s.preparing.Load() {
			t.Error("nonce RPC ran inside Store.Update")
		}

		return next(ctx, req)
	}
}

func TestSendRawReadsNonceOutsideStore(t *testing.T) {
	store := &nonceCheckingStore{
		MemoryJournal: evmkit.NewMemoryStore(1337),
	}
	middleware := func(next evmkit.Handler) evmkit.Handler {
		return store.checkNonce(t, next)
	}
	chain := evmtest.New(t, evmkit.WithStore(store), evmkit.WithMiddleware(middleware))
	ctx := t.Context()
	alice := chain.Account("alice")
	to := chain.Account("bob").Address()

	signed, err := alice.SignTx(ctx, types.NewTx(&types.LegacyTx{
		To:       &to,
		Gas:      21_000,
		GasPrice: units.Gwei(2),
	}), new(big.Int).SetUint64(chain.Client().ChainID()))
	if err != nil {
		t.Fatal(err)
	}

	p, err := chain.Client().WithSigner(alice).SendRaw(ctx, signed)
	if err != nil {
		t.Fatal(err)
	}

	if hash, err := p.Hash(); err != nil || hash != signed.Hash() {
		t.Fatalf("raw attempt hash = %s, %v", hash, err)
	}
}
