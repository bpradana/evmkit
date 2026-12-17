// Package evmtest runs isolated in-process EVM chains and scripted RPCs for tests.
package evmtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/chains"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient/simulated"
)

// Account is a deterministic funded test signer.
type Account struct {
	evmkit.Signer
}

// Chain contains a go-ethereum simulated backend and an evmkit client.
type Chain struct {
	t            testing.TB
	backend      *simulated.Backend
	transport    *chainTransport
	client       *evmkit.Client
	accounts     map[string]Account
	mu           sync.Mutex
	faults       []Fault
	miningStalls atomic.Int32
	closeOnce    sync.Once
	closeErr     error
}

// New starts a chain and registers cleanup. Its keys are public test fixtures.
func New(t testing.TB, opts ...evmkit.Option) *Chain {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	ch, err := Open(ctx, opts...)
	if err != nil {
		t.Fatal(err)
	}

	ch.t = t
	t.Cleanup(func() {
		_ = ch.Close()
	})

	return ch
}

// Open starts a chain for callers outside a Go test. Call Close to stop it.
// The deterministic fixture accounts are for local testing.
func Open(ctx context.Context, opts ...evmkit.Option) (*Chain, error) {
	ch := &Chain{
		accounts: make(map[string]Account),
	}

	alloc := make(types.GenesisAlloc)

	for _, name := range []string{"alice", "bob", "carol", "treasury"} {
		account := fixture(name)
		ch.accounts[name] = account

		alloc[account.Address()] = types.Account{
			Balance: fixtureBalance(name),
		}
	}

	ch.backend = simulated.NewBackend(alloc)

	ch.transport = &chainTransport{
		ch: ch,
	}

	defaults := []evmkit.Option{evmkit.WithChain(chains.Custom(1337, "Simulated", "ETH", ch.URL())), evmkit.WithRetry(0, nil), evmkit.WithTransport(ch.transport)}

	client, err := evmkit.New(ctx, append(defaults, opts...)...)
	if err != nil {
		return nil, errors.Join(err, ch.backend.Close())
	}

	ch.client = client

	return ch, nil
}

// Close stops the client and simulated backend.
func (c *Chain) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = errors.Join(c.client.Close(), c.backend.Close())
	})

	return c.closeErr
}

func (c *Chain) fail(err error) {
	if c.t != nil {
		c.t.Helper()
		c.t.Fatal(err)
	}

	panic(err)
}

func fixtureBalance(name string) *big.Int {
	if name == "treasury" {
		return units.Ether("1000000")
	}

	return units.Ether("10000")
}

func fixture(name string) Account {
	key := crypto.Keccak256([]byte("evmkit test fixture: " + name))

	s, err := evmkit.PrivateKey(hexutil.Encode(key))
	if err != nil {
		panic(err)
	}

	return Account{
		s,
	}
}

// Client returns the evmkit client for the simulated chain.
func (c *Chain) Client() *evmkit.Client {
	return c.client
}

// URL returns the synthetic endpoint for this chain's Transport.
func (c *Chain) URL() string {
	return "http://simulated.evmkit.invalid"
}

// Transport returns a handle for connecting an additional test client.
func (c *Chain) Transport() evmkit.Transport {
	return c.transport
}

// Account returns a funded test account, funding new names from the treasury.
func (c *Chain) Account(name string) Account {
	c.mu.Lock()
	account, ok := c.accounts[name]
	treasury := c.accounts["treasury"]
	c.mu.Unlock()

	if ok {
		return account
	}

	account = fixture(name)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	p, err := c.client.WithSigner(treasury).Send(ctx, evmkit.Tx{
		To:    account.Address(),
		Value: units.Ether("10000"),
	}, evmkit.Key("evmtest-fund-"+name))
	if err != nil {
		c.fail(err)
	}

	c.Mine(1)

	if _, err := p.Wait(ctx); err != nil {
		c.fail(err)
	}

	c.mu.Lock()
	c.accounts[name] = account
	c.mu.Unlock()

	return account
}

// Mine seals n blocks.
func (c *Chain) Mine(n int) {
	if c.miningStalls.Load() > 0 {
		return
	}

	for range n {
		c.backend.Commit()
	}
}

// Warp advances chain time and seals a new block.
func (c *Chain) Warp(d time.Duration) {
	if err := c.backend.AdjustTime(d); err != nil {
		c.fail(err)
	}
}

// Snapshot returns the current block hash for subsequent ForkFrom calls.
func (c *Chain) Snapshot() common.Hash {
	header, err := c.backend.Client().HeaderByNumber(context.Background(), nil)
	if err != nil {
		c.fail(err)
	}

	return header.Hash()
}

// ForkFrom makes subsequent blocks extend the specified parent.
func (c *Chain) ForkFrom(parent common.Hash) {
	if err := c.backend.Fork(parent); err != nil {
		c.fail(err)
	}
}

// StallMining pauses Mine and returns an idempotent resume function.
func (c *Chain) StallMining() func() {
	c.miningStalls.Add(1)

	return sync.OnceFunc(func() {
		c.miningStalls.Add(-1)
	})
}

// DropNextReply accepts the next broadcast and hides its response.
func (c *Chain) DropNextReply() {
	c.Faults(TimeoutAfterAccept())
}

// Reorg replaces depth canonical blocks and seals one additional block to
// make the replacement branch longer. It advances time to distinguish the branches.
func (c *Chain) Reorg(depth int) {
	ctx := context.Background()

	head, err := c.backend.Client().BlockNumber(ctx)
	if err != nil {
		c.fail(err)
	}

	if depth <= 0 || uint64(depth) > head || c.miningStalls.Load() > 0 {
		c.fail(fmt.Errorf("evmtest: cannot reorg %d blocks at height %d", depth, head))
	}

	parent, err := c.backend.Client().HeaderByNumber(ctx, new(big.Int).SetUint64(head-uint64(depth)))
	if err != nil {
		c.fail(err)
	}

	c.backend.Rollback()
	c.ForkFrom(parent.Hash())
	c.Warp(2 * time.Hour)
	c.Mine(depth)
}

// Fault changes the outcome of the next matching RPC request.
type Fault struct {
	method    string
	after     bool
	rejection *RPCFailure
}

// DropNextBroadcast returns an unavailable response without submitting bytes.
func DropNextBroadcast() Fault {
	return Fault{
		method: "eth_sendRawTransaction",
	}
}

// RejectNextTransaction answers the next broadcast with the given JSON-RPC
// error before passing any bytes to the simulated node.
func RejectNextTransaction(failure RPCFailure) Fault {
	return Fault{
		method:    "eth_sendRawTransaction",
		rejection: &failure,
	}
}

// TimeoutAfterAccept delivers signed bytes to the node before hiding its reply.
func TimeoutAfterAccept() Fault {
	return Fault{
		method: "eth_sendRawTransaction",
		after:  true,
	}
}

// Faults installs faults in the order supplied.
func (c *Chain) Faults(faults ...Fault) {
	c.mu.Lock()
	c.faults = append(c.faults, faults...)
	c.mu.Unlock()
}

func (c *Chain) fault(method string) (Fault, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for i, f := range c.faults {
		if f.method == method {
			c.faults = append(c.faults[:i], c.faults[i+1:]...)
			return f, true
		}
	}

	return Fault{}, false
}

// AssertBalance checks the native balance of an address.
func AssertBalance(t testing.TB, c interface{ Client() *evmkit.Client }, address common.Address, want *big.Int) {
	t.Helper()

	got, err := c.Client().Balance(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}

	if got.Cmp(want) != 0 {
		t.Fatalf("balance of %s = %s; want %s", address, got, want)
	}
}

// AssertTokenBalance checks an ERC-20 balance in raw token units.
func AssertTokenBalance(t testing.TB, c interface{ Client() *evmkit.Client }, token, owner common.Address, want *big.Int) {
	t.Helper()

	selector := crypto.Keccak256([]byte("balanceOf(address)"))[:4:4]
	data := append(selector, common.LeftPadBytes(owner.Bytes(), 32)...)

	result, err := c.Client().Call(t.Context(), evmkit.Call{
		To:   &token,
		Data: data,
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(result) != 32 {
		t.Fatalf("balanceOf returned %d bytes; want 32", len(result))
	}

	got := new(big.Int).SetBytes(result)

	if got.Cmp(want) != 0 {
		t.Fatalf("token %s balance of %s = %s; want %s", token, owner, got, want)
	}
}

// AssertEmitted returns the first receipt event accepted by decode. The decoder
// reports false for unrelated logs and returns an error for malformed matches.
func AssertEmitted[T any](t testing.TB, receipt *evmkit.Receipt, decode func(*types.Log) (T, bool, error)) T {
	t.Helper()

	if receipt != nil && receipt.Receipt != nil {
		for _, log := range receipt.Logs {
			value, matched, err := decode(log)
			if err != nil {
				t.Fatal(err)
			}

			if matched {
				return value
			}
		}
	}

	t.Fatal("receipt did not emit the expected event")

	var zero T

	return zero
}

// AssertReverts checks a decoded revert reason.
func AssertReverts(t testing.TB, err error, want string) {
	t.Helper()

	var target *evmkit.RevertError
	if !errors.As(err, &target) || target.Reason != want {
		t.Fatalf("expected revert %q; got %v", want, err)
	}
}

type request struct {
	ID     json.RawMessage   `json:"id"`
	Method string            `json:"method"`
	Params []json.RawMessage `json:"params"`
}
type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCFailure     `json:"error,omitempty"`
}

// RPCFailure provides an explicit JSON-RPC error for a fake call.
type RPCFailure struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}
