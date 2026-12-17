package evmkit

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Store atomically prepares signed attempts for one chain. It coordinates
// concurrent clients sharing the same store and retains completed operations.
type Store interface {
	// Put records or updates a signed attempt.
	Put(context.Context, Entry) error
	// ByKey recovers the original attempt for an idempotency key.
	ByKey(context.Context, common.Address, string) (Entry, bool, error)
	// Open lists unresolved attempts.
	Open(context.Context, common.Address) ([]Entry, error)
	// ByNonce lists all attempts at a nonce, including finalized attempts.
	ByNonce(context.Context, common.Address, uint64) ([]Entry, error)
	ChainID() uint64
	// Update serializes operations for from. It invokes prepare once with a
	// consistent view of prior attempts and commits the returned entry before
	// returning success. A callback error aborts the update. Returning a zero
	// entry is a read-only operation. Only ErrCommitUnknown may return an entry
	// when the store cannot determine whether it committed.
	Update(ctx context.Context, from common.Address, prepare func(AccountStore) (Entry, error)) (Entry, error)
}

// AccountStore is valid only inside a Store.Update callback.
type AccountStore interface {
	ByKey(context.Context, string) (Entry, bool, error)
	ByNonce(context.Context, uint64) ([]Entry, error)
	// NextNonce returns the local high-water mark, including settled attempts.
	NextNonce(context.Context) (uint64, error)
}

// CommitError identifies the attempt affected by an uncertain database commit.
// Its signed bytes may be recovered from the store once it is reachable.
type CommitError struct {
	ChainID uint64
	Sender  common.Address
	Key     string
	Hash    common.Hash
	Nonce   uint64
	Cause   error
}

func (e *CommitError) Error() string {
	return fmt.Sprintf("%s for transaction %s: %v", ErrCommitUnknown, e.Hash, e.Cause)
}

func (e *CommitError) Unwrap() []error {
	if e.Cause == nil {
		return []error{ErrCommitUnknown}
	}

	return []error{ErrCommitUnknown, e.Cause}
}

// NewMemoryStore creates a store scoped to chainID. Share the instance among
// clients to coordinate in one process. It retains history until discarded
// and loses all records when the process exits.
func NewMemoryStore(chainID uint64) *MemoryJournal {
	return &MemoryJournal{
		chain: chainID,
	}
}

// ChainID reports the configured chain for a memory store.
func (j *MemoryJournal) ChainID() uint64 {
	return j.chain
}

type memoryStoreAccount struct {
	*MemoryJournal
	from common.Address
}

func (a memoryStoreAccount) ByKey(ctx context.Context, key string) (Entry, bool, error) {
	return a.MemoryJournal.ByKey(ctx, a.from, key)
}

func (a memoryStoreAccount) ByNonce(ctx context.Context, nonce uint64) ([]Entry, error) {
	return a.MemoryJournal.ByNonce(ctx, a.from, nonce)
}

func (a memoryStoreAccount) NextNonce(ctx context.Context) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	if s := a.accounts[a.from]; s != nil {
		return s.next, nil
	}

	return 0, nil
}

// Update prepares and records an attempt under a sender-specific lock.
func (j *MemoryJournal) Update(ctx context.Context, from common.Address, prepare func(AccountStore) (Entry, error)) (Entry, error) {
	if j.chain == 0 {
		return Entry{}, journalError(errors.New("memory store requires a chain ID"))
	}

	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}

	value, ok := j.gates.Load(from)
	if !ok {
		value, _ = j.gates.LoadOrStore(from, &accountState{
			gate: make(chan struct{}, 1),
		})
	}

	gate := value.(*accountState)
	if err := gate.lock(ctx); err != nil {
		return Entry{}, err
	}
	defer gate.unlock()

	e, err := prepare(memoryStoreAccount{
		MemoryJournal: j,
		from:          from,
	})
	if err != nil || e.Hash == (common.Hash{}) {
		return Entry{}, err
	}

	if e.From != from || e.ChainID != j.chain {
		return Entry{}, journalError(errors.New("prepared attempt has the wrong store scope"))
	}

	if err := j.Put(ctx, e); err != nil {
		return Entry{}, journalError(err)
	}

	return e, nil
}

var errLatestNonceRequired = errors.New("evmkit: latest nonce required for authorization reconciliation")

func storeNonce(ctx context.Context, account AccountStore, network uint64, latest *uint64, o txOptions) (uint64, error) {
	next, err := account.NextNonce(ctx)
	if err != nil {
		return 0, err
	}

	if next > 0 {
		attempts, err := account.ByNonce(ctx, next-1)
		if err != nil {
			return 0, journalError(err)
		}

		for _, attempt := range attempts {
			if len(attempt.Signed) == 0 || attempt.Signed[0] != types.SetCodeTxType {
				continue
			}

			var tx types.Transaction
			if err := tx.UnmarshalBinary(attempt.Signed); err != nil {
				return 0, journalError(err)
			}

			for _, auth := range tx.SetCodeAuthorizations() {
				sender, err := auth.Authority()
				if err != nil {
					return 0, journalError(err)
				}

				if sender == attempt.From {
					if latest == nil {
						return 0, errLatestNonceRequired
					}

					if *latest <= attempt.Nonce {
						return 0, fmt.Errorf("%w: wait for self-sponsored authorization at nonce %d to settle", ErrNonceConflict, attempt.Nonce)
					}

					network = max(network, *latest)

					break
				}
			}
		}
	}

	next = max(next, network)
	if next == math.MaxUint64 || o.nonce != nil && *o.nonce == math.MaxUint64 {
		return 0, ErrNonceExhausted
	}

	if o.nonce != nil && *o.nonce != next {
		return 0, fmt.Errorf("%w: requested nonce %d, next managed nonce %d", ErrNonceConflict, *o.nonce, next)
	}

	return next, nil
}
