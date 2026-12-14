package evmtest

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os/exec"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/chains"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

// AnvilConfig configures a local Foundry Anvil process. With a ForkURL, the
// upstream provider must serve state at the optional ForkBlock.
type AnvilConfig struct {
	Binary    string
	ForkURL   string
	ForkBlock *uint64
	// ForkCacheDir stores upstream RPC state for a pinned fork.
	ForkCacheDir string
	// ForkOffline serves cached state and fails any upstream cache miss.
	ForkOffline bool
}

// Anvil is a local process with its own EVM RPC endpoint.
type Anvil struct {
	t          testing.TB
	accounts   map[string]Account
	funding    sync.Mutex
	client     *evmkit.Client
	process    *exec.Cmd
	done       chan struct{}
	exitErr    error
	closeOnce  sync.Once
	closeErr   error
	closeCache func() error
}

// NewAnvil starts a local Anvil node and registers test cleanup.
func NewAnvil(t testing.TB, cfg AnvilConfig) *Anvil {
	t.Helper()

	node, err := StartAnvil(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}

	node.t = t

	t.Cleanup(func() {
		_ = node.Close()
	})

	return node
}

// StartAnvil starts an Anvil node bound to a loopback address. Call Close to
// terminate it. The node uses Anvil's default chain ID even on a fork.
func StartAnvil(ctx context.Context, cfg AnvilConfig) (*Anvil, error) {
	if cfg.ForkBlock != nil && cfg.ForkURL == "" {
		return nil, errors.New("evmtest: a fork block requires a fork URL")
	}

	binary := cfg.Binary
	if binary == "" {
		binary = "anvil"
	}

	if cfg.ForkOffline && cfg.ForkCacheDir == "" {
		return nil, errors.New("evmtest: offline fork requires a cache directory")
	}

	forkURL := cfg.ForkURL

	var closeCache func() error

	if cfg.ForkCacheDir != "" {
		var err error

		forkURL, closeCache, err = startForkCache(cfg)
		if err != nil {
			return nil, err
		}
	}

	ready := false
	defer func() {
		if !ready && closeCache != nil {
			_ = closeCache()
		}
	}()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	address := listener.Addr().(*net.TCPAddr)

	args := []string{"--host", "127.0.0.1", "--port", strconv.Itoa(address.Port), "--chain-id", "31337", "--silent"}
	if forkURL != "" {
		args = append(args, "--fork-url", forkURL)
	}

	if closeCache != nil {
		args = append(args, "--no-storage-caching")
	}

	if cfg.ForkBlock != nil {
		args = append(args, "--fork-block-number", strconv.FormatUint(*cfg.ForkBlock, 10))
	}

	if err = listener.Close(); err != nil {
		return nil, err
	}

	process := exec.CommandContext(ctx, binary, args...)
	if err = process.Start(); err != nil {
		return nil, fmt.Errorf("evmtest: start Anvil: %w", err)
	}

	node := &Anvil{
		process:  process,
		accounts: make(map[string]Account),
		done:     make(chan struct{}),
	}
	go func() {
		node.exitErr = process.Wait()
		close(node.done)
	}()

	startup, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	timer := time.NewTicker(50 * time.Millisecond)
	defer timer.Stop()

	for {
		select {
		case <-node.done:
			return nil, fmt.Errorf("evmtest: Anvil exited before becoming ready: %v", node.exitErr)
		case <-startup.Done():
			return nil, errors.Join(fmt.Errorf("evmtest: Anvil startup: %w", startup.Err()), node.Close())
		case <-timer.C:
			probe, cancel := context.WithTimeout(startup, 250*time.Millisecond)
			client, err := evmkit.Dial(probe, "http://"+address.String(),
				evmkit.WithChain(chains.Anvil()),
			)

			cancel()

			if err == nil {
				node.client = client
				node.closeCache = closeCache
				ready = true

				return node, nil
			}
		}
	}
}

// Client returns the evmkit client for the local node.
func (a *Anvil) Client() *evmkit.Client {
	return a.client
}

// Account returns the same deterministic funded signer as Chain.Account.
func (a *Anvil) Account(name string) Account {
	a.funding.Lock()
	defer a.funding.Unlock()

	if account, ok := a.accounts[name]; ok {
		return account
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	account := fixture(name)
	if err := a.SetBalance(ctx, account.Address(), fixtureBalance(name)); err != nil {
		a.fail(err)
	}

	a.accounts[name] = account

	return account
}

// Mine produces n blocks on Anvil.
func (a *Anvil) Mine(n int) {
	if n <= 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := a.client.RPC().CallContext(ctx, nil, "anvil_mine", hexutil.EncodeUint64(uint64(n))); err != nil {
		a.fail(err)
	}
}

func (a *Anvil) fail(err error) {
	if a.t != nil {
		a.t.Helper()
		a.t.Fatal(err)
	}

	panic(err)
}

// Close closes the client and stops the local process.
func (a *Anvil) Close() error {
	a.closeOnce.Do(func() {
		if a.client != nil {
			a.closeErr = a.client.Close()
		}

		if a.process != nil {
			_ = a.process.Process.Kill()
			<-a.done
		}

		if a.closeCache != nil {
			a.closeErr = errors.Join(a.closeErr, a.closeCache())
		}
	})

	return a.closeErr
}

// Impersonate unlocks an account for node-signed eth_sendTransaction on Anvil.
func (a *Anvil) Impersonate(ctx context.Context, address common.Address) error {
	return a.client.RPC().CallContext(ctx, nil, "anvil_impersonateAccount", address)
}

// StopImpersonating ends impersonation of an account.
func (a *Anvil) StopImpersonating(ctx context.Context, address common.Address) error {
	return a.client.RPC().CallContext(ctx, nil, "anvil_stopImpersonatingAccount", address)
}

// SetBalance replaces an account's native balance on Anvil.
func (a *Anvil) SetBalance(ctx context.Context, address common.Address, amount *big.Int) error {
	if amount == nil || amount.Sign() < 0 || amount.BitLen() > 256 {
		return errors.New("evmtest: Anvil balance must be a uint256")
	}

	return a.client.RPC().CallContext(ctx, nil, "anvil_setBalance", address, hexutil.EncodeBig(amount))
}

// SetStorage replaces one contract storage slot on Anvil.
func (a *Anvil) SetStorage(ctx context.Context, address common.Address, slot, value common.Hash) error {
	index := hexutil.EncodeBig(new(big.Int).SetBytes(slot[:]))
	return a.client.RPC().CallContext(ctx, nil, "anvil_setStorageAt", address, index, value)
}
