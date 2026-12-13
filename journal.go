package evmkit

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

// EntryState describes a journaled transaction's lifecycle.
type EntryState string

const (
	// EntryPrepared contains signed bytes that have been persisted.
	EntryPrepared EntryState = "prepared"
	// EntryBroadcast records a node acknowledgment.
	EntryBroadcast EntryState = "broadcast"
	// EntryFinal records a finalized canonical receipt.
	EntryFinal EntryState = "final"
	// EntrySuperseded identifies a transaction whose nonce was finalized by another hash.
	EntrySuperseded EntryState = "superseded"
)

// Entry stores exact signed bytes and the logical payment they represent.
type Entry struct {
	ChainID      uint64
	From         common.Address
	Key          string
	Nonce        uint64
	Hash         common.Hash
	Payload      common.Hash
	Replaces     common.Hash
	Signed       []byte
	State        EntryState
	CreatedAt    time.Time
	Cancellation bool
}

// Journal persists signed transactions. Put must complete before any broadcast.
// Implementations must preserve entries keyed by chain, sender, and hash,
// and return the original keyed payment from ByKey.
type Journal interface {
	Put(context.Context, Entry) error
	ByKey(context.Context, common.Address, string) (Entry, bool, error)
	Open(context.Context, common.Address) ([]Entry, error)
}

// JournalHistory optionally exposes finalized and superseded attempts for a nonce.
// Wait uses this to find a winning replacement even after a process restart.
type JournalHistory interface {
	ByNonce(context.Context, common.Address, uint64) ([]Entry, error)
}

// TransactionalJournal supports storing prepared bytes in an application's SQL
// transaction for atomic commit with its business state.
type TransactionalJournal interface {
	PutInTx(context.Context, *sql.Tx, Entry) error
	ByKeyInTx(context.Context, *sql.Tx, common.Address, string) (Entry, bool, error)
	OpenInTx(context.Context, *sql.Tx, common.Address) ([]Entry, error)
}

// NonceManager allocates and completes nonce reservations. Done(false) means
// no signed bytes exist, so a reservation can be released.
type NonceManager interface {
	Next(context.Context, common.Address) (uint64, error)
	Done(common.Address, uint64, bool)
}

// MemoryJournal is a concurrent journal scoped to a single process.
type MemoryJournal struct {
	mu      sync.RWMutex
	entries map[common.Hash]Entry
}

// NewMemoryJournal creates an empty in-process journal.
func NewMemoryJournal() *MemoryJournal {
	return &MemoryJournal{
		entries: make(map[common.Hash]Entry),
	}
}

// Put records or updates a transaction and checks idempotency conflicts.
func (j *MemoryJournal) Put(ctx context.Context, e Entry) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	j.mu.Lock()
	defer j.mu.Unlock()

	if j.entries == nil {
		j.entries = make(map[common.Hash]Entry)
	}

	for _, old := range j.entries {
		if old.ChainID != e.ChainID || old.From != e.From {
			continue
		}

		if old.Hash == e.Hash {
			if !bytes.Equal(old.Signed, e.Signed) {
				return errors.New("evmkit: journal hash collision")
			}

			if old.State == EntryFinal || old.State == EntrySuperseded {
				return nil
			}

			if e.Key == "" {
				e.Key = old.Key
			}
		}

		if e.Key != "" && old.Key == e.Key && (old.Payload != e.Payload || old.Nonce != e.Nonce) {
			return ErrKeyReused
		}
	}

	e.Signed = bytes.Clone(e.Signed)
	j.entries[e.Hash] = e

	return nil
}

// ByKey returns the original transaction for a logical payment.
func (j *MemoryJournal) ByKey(ctx context.Context, from common.Address, key string) (Entry, bool, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, false, err
	}

	j.mu.RLock()
	defer j.mu.RUnlock()

	for _, e := range j.entries {
		if e.From == from && e.Key == key && key != "" && e.Replaces == (common.Hash{}) {
			e.Signed = bytes.Clone(e.Signed)
			return e, true, nil
		}
	}

	return Entry{}, false, nil
}

// Open returns signed transactions that still require settlement.
func (j *MemoryJournal) Open(ctx context.Context, from common.Address) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	j.mu.RLock()
	defer j.mu.RUnlock()

	var entries []Entry
	for _, e := range j.entries {
		if e.From == from && e.State != EntryFinal && e.State != EntrySuperseded {
			e.Signed = bytes.Clone(e.Signed)
			entries = append(entries, e)
		}
	}

	slices.SortFunc(entries, func(a, b Entry) int {
		return a.CreatedAt.Compare(b.CreatedAt)
	})

	return entries, nil
}

// ByNonce returns all known attempts for an address and nonce.
func (j *MemoryJournal) ByNonce(ctx context.Context, from common.Address, nonce uint64) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	j.mu.RLock()
	defer j.mu.RUnlock()

	var result []Entry

	for _, e := range j.entries {
		if e.From == from && e.Nonce == nonce {
			e.Signed = bytes.Clone(e.Signed)
			result = append(result, e)
		}
	}

	return result, nil
}
