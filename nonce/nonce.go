// Package nonce provides nonce allocation strategies.
package nonce

import (
	"context"
	"errors"
	"math"
	"sync"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
)

// Source reads the pending nonce for an address.
type Source interface {
	PendingNonceAt(context.Context, common.Address) (uint64, error)
}

// Node asks the node for each allocation. Use only with a serialized sender.
func Node(source Source) evmkit.NonceManager {
	return node{
		source,
	}
}

type node struct {
	source Source
}

func (n node) Next(ctx context.Context, a common.Address) (uint64, error) {
	return n.source.PendingNonceAt(ctx, a)
}
func (node) Done(common.Address, uint64, bool) {}

// Local allocates consecutive nonces and reuses only unsigned reservations.
func Local(source Source) evmkit.NonceManager {
	return &local{
		source:   source,
		accounts: make(map[common.Address]*account),
	}
}

type local struct {
	source   Source
	mu       sync.Mutex
	accounts map[common.Address]*account
}
type account struct {
	mu    sync.Mutex
	next  uint64
	ready bool
	open  map[uint64]bool
	free  []uint64
}

func (l *local) get(a common.Address) *account {
	l.mu.Lock()
	defer l.mu.Unlock()

	v := l.accounts[a]
	if v == nil {
		v = &account{
			open: make(map[uint64]bool),
		}
		l.accounts[a] = v
	}

	return v
}

func (l *local) Next(ctx context.Context, a common.Address) (uint64, error) {
	v := l.get(a)
	v.mu.Lock()
	defer v.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return 0, err
	}

	if !v.ready {
		n, err := l.source.PendingNonceAt(ctx, a)
		if err != nil {
			return 0, err
		}

		v.next, v.ready = n, true
	}

	if len(v.free) > 0 {
		i := len(v.free) - 1
		n := v.free[i]
		v.free = v.free[:i]
		v.open[n] = true

		return n, nil
	}

	if v.next == math.MaxUint64 {
		return 0, errors.New("nonce: allocation exhausted")
	}

	n := v.next
	v.next++
	v.open[n] = true

	return n, nil
}

func (l *local) Done(a common.Address, n uint64, signed bool) {
	v := l.get(a)
	v.mu.Lock()
	defer v.mu.Unlock()

	if !v.open[n] {
		return
	}

	delete(v.open, n)

	if !signed {
		v.free = append(v.free, n)
	}
}
