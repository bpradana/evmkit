package evmkit

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"math"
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
	// EntryBroadcastUnknown records an attempted broadcast with no definitive outcome.
	EntryBroadcastUnknown EntryState = "send_unknown"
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
	Settlement   *Settlement
}

// Settlement records the canonical receipt observed at finality.
type Settlement struct {
	BlockNumber uint64
	BlockHash   common.Hash
	Status      uint64
	GasUsed     uint64
	FinalizedAt time.Time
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

type memoryEntryID struct {
	chain uint64
	hash  common.Hash
}

type memoryAccount struct {
	next    uint64
	entries map[memoryEntryID]Entry
	keys    map[string]map[uint64]memoryEntryID
	open    map[memoryEntryID]struct{}
	nonces  map[uint64][]memoryEntryID
}

// MemoryJournal is a concurrent journal scoped to a single process.
type MemoryJournal struct {
	chain    uint64
	gates    sync.Map
	mu       sync.RWMutex
	accounts map[common.Address]*memoryAccount
}

// NewMemoryJournal creates an empty in-process journal.
func NewMemoryJournal() *MemoryJournal {
	return &MemoryJournal{}
}

// Put records or updates a transaction and checks idempotency conflicts.
func (j *MemoryJournal) Put(ctx context.Context, e Entry) error {
	if j.chain != 0 && e.ChainID != j.chain {
		return ErrWrongChain
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	j.mu.Lock()
	defer j.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	if j.accounts == nil {
		j.accounts = make(map[common.Address]*memoryAccount)
	}

	account := j.accounts[e.From]
	if account == nil {
		account = &memoryAccount{
			entries: make(map[memoryEntryID]Entry),
			keys:    make(map[string]map[uint64]memoryEntryID),
			open:    make(map[memoryEntryID]struct{}),
			nonces:  make(map[uint64][]memoryEntryID),
		}
		j.accounts[e.From] = account
	}

	id := memoryEntryID{
		chain: e.ChainID,
		hash:  e.Hash,
	}

	old, exists := account.entries[id]
	if exists {
		if !bytes.Equal(old.Signed, e.Signed) || old.Nonce != e.Nonce || old.Replaces != e.Replaces || old.Cancellation != e.Cancellation {
			return fmt.Errorf("%w: journal hash collision", ErrJournal)
		}

		if old.Key != "" && e.Key != "" && (old.Key != e.Key || old.Payload != e.Payload) {
			return ErrKeyReused
		}

		if old.State == EntryFinal || old.State == EntrySuperseded || old.Key != "" && e.Key == "" || old.State == EntryBroadcast && (e.State == EntryPrepared || e.State == EntryBroadcastUnknown) ||
			old.State == EntryBroadcastUnknown && e.State == EntryPrepared {
			return nil
		}

		e.CreatedAt = old.CreatedAt
	}

	if e.Key != "" {
		byChain := account.keys[e.Key]
		if byChain == nil {
			byChain = make(map[uint64]memoryEntryID)
			account.keys[e.Key] = byChain
		}

		previous, found := byChain[e.ChainID]
		if found {
			keyed := account.entries[previous]
			if keyed.Payload != e.Payload || keyed.Nonce != e.Nonce {
				return ErrKeyReused
			}
		}

		if !found || account.entries[previous].Replaces != (common.Hash{}) && e.Replaces == (common.Hash{}) {
			byChain[e.ChainID] = id
		}
	}

	if !exists {
		if e.Nonce == math.MaxUint64 {
			account.next = math.MaxUint64
		} else {
			account.next = max(account.next, e.Nonce+1)
		}

		account.nonces[e.Nonce] = append(account.nonces[e.Nonce], id)
	}

	if e.State == EntryFinal || e.State == EntrySuperseded {
		delete(account.open, id)
	} else {
		account.open[id] = struct{}{}
	}

	e = cloneEntry(e)
	account.entries[id] = e

	return nil
}

// ByKey returns the original transaction for a logical payment.
func (j *MemoryJournal) ByKey(ctx context.Context, from common.Address, key string) (Entry, bool, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, false, err
	}

	j.mu.RLock()
	defer j.mu.RUnlock()

	if account := j.accounts[from]; account != nil {
		for _, id := range account.keys[key] {
			e := account.entries[id]
			if e.Replaces == (common.Hash{}) {
				e = cloneEntry(e)
				return e, true, nil
			}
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

	account := j.accounts[from]
	if account == nil {
		return nil, nil
	}

	entries := make([]Entry, 0, len(account.open))
	for id := range account.open {
		e := account.entries[id]
		e = cloneEntry(e)
		entries = append(entries, e)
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

	account := j.accounts[from]
	if account == nil {
		return nil, nil
	}

	ids := account.nonces[nonce]

	result := make([]Entry, 0, len(ids))
	for _, id := range ids {
		e := account.entries[id]
		e = cloneEntry(e)
		result = append(result, e)
	}

	return result, nil
}

func cloneEntry(e Entry) Entry {
	e.Signed = bytes.Clone(e.Signed)
	if e.Settlement != nil {
		settlement := *e.Settlement
		e.Settlement = &settlement
	}

	return e
}
