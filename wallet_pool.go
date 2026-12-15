package evmkit

import (
	"context"
	"fmt"
	"math/big"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// WalletPool distributes transactions among independent signer accounts.
type WalletPool struct {
	wallets []*Wallet
	mu      sync.Mutex
	next    int
}

// NewWalletPool creates a round-robin pool of wallets.
func NewWalletPool(c *Client, signers ...Signer) *WalletPool {
	p := &WalletPool{}

	for _, s := range signers {
		if s != nil {
			p.wallets = append(p.wallets, c.WithSigner(s))
		}
	}

	return p
}

// Send distributes unkeyed sends round-robin. A keyed send first checks all
// configured signers' journals, then hashes the key if it is new. Keep prior
// signers available for retries and coordinate membership across clients.
func (p *WalletPool) Send(ctx context.Context, tx Tx, opts ...TxOption) (*Pending, error) {
	return submission(p.send(ctx, tx, options(opts)))
}

func (p *WalletPool) send(ctx context.Context, tx Tx, o txOptions) *Pending {
	if len(p.wallets) == 0 {
		return failed(fmt.Errorf("%w: wallet pool has no signers", ErrNoSigner))
	}

	if o.key != "" {
		return p.sendKeyed(ctx, tx, o)
	}

	p.mu.Lock()
	i := p.next
	p.next = (p.next + 1) % len(p.wallets)
	p.mu.Unlock()

	return p.wallets[i].submit(ctx, tx, false, true, o)
}

func (p *WalletPool) sendKeyed(ctx context.Context, tx Tx, o txOptions) *Pending {
	c := p.wallets[0].c
	hash := crypto.Keccak256([]byte(o.key))
	index := new(big.Int).SetBytes(hash)

	i := int(index.Mod(index, big.NewInt(int64(len(p.wallets)))).Int64())
	if c.cfg.Mode != "live" || o.sqlTx != nil {
		return p.wallets[i].submit(ctx, tx, false, true, o)
	}

	ctx, done, err := c.activity(ctx)
	if err != nil {
		return failed(err)
	}
	defer done()

	// Bound lock storage while coordinating retries across pools on this client.
	value, ok := c.poolKeys.Load(hash[0])
	if !ok {
		value, _ = c.poolKeys.LoadOrStore(hash[0], make(chan struct{}, 1))
	}

	gate := value.(chan struct{})
	select {
	case gate <- struct{}{}:
	case <-ctx.Done():
		return failed(ctx.Err())
	}

	defer func() {
		<-gate
	}()

	var owner *Wallet

	checked := make(map[common.Address]bool)

	for _, wallet := range p.wallets {
		from := wallet.Address()
		if checked[from] {
			continue
		}

		checked[from] = true

		found, err := wallet.hasPoolKey(ctx, o.key)
		if err != nil {
			return failed(err)
		}

		if found {
			if owner != nil {
				return failed(journalError(ErrKeyReused))
			}

			owner = wallet
		}
	}

	if owner == nil {
		owner = p.wallets[i]
	}

	return owner.submit(ctx, tx, false, true, o)
}

func (w *Wallet) hasPoolKey(ctx context.Context, key string) (bool, error) {
	from := w.Address()

	state := w.c.account(from)
	if err := state.lock(ctx); err != nil {
		return false, err
	}
	defer state.unlock()

	if err := state.checkTransaction(ctx, nil); err != nil {
		return false, err
	}

	if state.blocked != nil && state.blocked.Key == key {
		return true, nil
	}

	_, found, err := w.c.journal.ByKey(ctx, from, key)
	if err != nil {
		return false, journalError(err)
	}

	return found, nil
}
