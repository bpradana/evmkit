package evmkit

import (
	"context"
	"errors"
	"math/big"
	"sync"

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

// Send submits a transaction using the next wallet.
func (p *WalletPool) Send(ctx context.Context, tx Tx, opts ...TxOption) *Pending {
	p.mu.Lock()
	if len(p.wallets) == 0 {
		p.mu.Unlock()

		return &Pending{
			err: errors.New("evmkit: wallet pool has no signers"),
		}
	}

	i := p.next

	if key := options(opts).key; key != "" {
		hash := crypto.Keccak256([]byte(key))
		index := new(big.Int).SetBytes(hash)
		i = int(index.Mod(index, big.NewInt(int64(len(p.wallets)))).Int64())
	} else {
		p.next = (p.next + 1) % len(p.wallets)
	}
	p.mu.Unlock()

	return p.wallets[i].Send(ctx, tx, opts...)
}
