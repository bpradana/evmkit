package explain

import (
	"bytes"
	"context"
	"errors"
	"sort"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
)

// Attempt associates a journal snapshot with observed RPC evidence. Signed bytes are omitted.
type Attempt struct {
	Hash         common.Hash       `json:"hash"`
	Replaces     common.Hash       `json:"replaces"`
	Nonce        uint64            `json:"nonce"`
	State        evmkit.EntryState `json:"journalState"`
	Cancellation bool              `json:"cancellation"`
	Result       Result            `json:"result"`
}

// ByKey reads a logical journal operation and its replacement attempts without mutating the store.
func ByKey(ctx context.Context, client *evmkit.Client, store evmkit.Store, sender common.Address, key string, opts Options) ([]Attempt, error) {
	if client == nil || store == nil || key == "" {
		return nil, errors.New("explain: client, store and idempotency key required")
	}

	if client.ChainID() != store.ChainID() {
		return nil, evmkit.ErrWrongChain
	}

	first, ok, err := store.ByKey(ctx, sender, key)
	if err != nil {
		return nil, err
	}

	if !ok {
		return nil, evmkit.ErrNotFound
	}

	entries, err := store.ByNonce(ctx, sender, first.Nonce)
	if err != nil {
		return nil, err
	}

	children := make(map[common.Hash][]common.Hash, len(entries))

	queue := []common.Hash{first.Hash}
	for _, entry := range entries {
		children[entry.Replaces] = append(children[entry.Replaces], entry.Hash)
		if entry.Key == key {
			queue = append(queue, entry.Hash)
		}
	}

	members := make(map[common.Hash]bool, len(entries))
	for len(queue) != 0 {
		hash := queue[0]
		queue = queue[1:]

		if members[hash] {
			continue
		}

		members[hash] = true
		queue = append(queue, children[hash]...)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].CreatedAt.Equal(entries[j].CreatedAt) {
			return bytes.Compare(entries[i].Hash[:], entries[j].Hash[:]) < 0
		}

		return entries[i].CreatedAt.Before(entries[j].CreatedAt)
	})

	out := make([]Attempt, 0, len(members))
	for _, entry := range entries {
		if !members[entry.Hash] {
			continue
		}

		r, err := Explain(ctx, client, entry.Hash, opts)
		if err != nil {
			return out, err
		}

		if r.Status == "not_observed" && entry.State == evmkit.EntryBroadcastUnknown {
			r.Classification = "broadcast_uncertainty"
			r.Evidence = append(r.Evidence, "journal_broadcast_unknown")
		}

		out = append(out, Attempt{
			Hash:     entry.Hash,
			Replaces: entry.Replaces,
			Nonce:    entry.Nonce,
			State:    entry.State,

			Cancellation: entry.Cancellation,
			Result:       r,
		})
	}

	return out, nil
}
