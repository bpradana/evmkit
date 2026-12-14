package evmkit

import (
	"errors"
	"sync"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestMemoryJournalStateAndCopies(t *testing.T) {
	j := NewMemoryJournal()
	from := common.HexToAddress("0xa")

	e := Entry{
		ChainID: 1,
		From:    from,
		Hash:    common.HexToHash("0x1"),
		Key:     "payment",
		Nonce:   7,
		Payload: common.HexToHash("0x2"),
		Signed:  []byte{1, 2},
		State:   EntryPrepared,
	}
	if err := j.Put(t.Context(), e); err != nil {
		t.Fatal(err)
	}

	e.Signed[0] = 9

	loaded, found, err := j.ByKey(t.Context(), from, e.Key)
	if err != nil || !found || loaded.Signed[0] != 1 {
		t.Fatalf("key = %+v, %t, %v", loaded, found, err)
	}

	loaded.State = EntryFinal
	if err := j.Put(t.Context(), loaded); err != nil {
		t.Fatal(err)
	}

	loaded.State = EntryPrepared
	if err := j.Put(t.Context(), loaded); err != nil {
		t.Fatal(err)
	}

	open, err := j.Open(t.Context(), from)
	if err != nil || len(open) != 0 {
		t.Fatalf("open = %v, %v", open, err)
	}

	history, err := j.ByNonce(t.Context(), from, 7)
	if err != nil || len(history) != 1 || history[0].State != EntryFinal {
		t.Fatalf("history = %+v, %v", history, err)
	}
}

func TestMemoryJournalRejectsConcurrentConflictingPayments(t *testing.T) {
	j := NewMemoryJournal()

	var wg sync.WaitGroup

	results := make(chan error, 2)

	for i := byte(1); i < 3; i++ {
		wg.Go(func() {
			results <- j.Put(t.Context(), Entry{
				ChainID: 1,
				Key:     "same",
				Nonce:   uint64(i),
				Hash: common.Hash{
					i,
				},
				Signed: []byte{i},
				State:  EntryPrepared,
			})
		})
	}

	wg.Wait()
	close(results)

	var success, conflicts int

	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ErrKeyReused):
			conflicts++
		default:
			t.Fatal(err)
		}
	}

	if success != 1 || conflicts != 1 {
		t.Fatalf("success = %d, conflicts = %d", success, conflicts)
	}
}

func TestMemoryJournalIndexesReplacementHistory(t *testing.T) {
	var journal MemoryJournal

	original := Entry{
		ChainID: 1,
		From:    common.HexToAddress("0x42"),
		Key:     "payout",
		Hash:    common.HexToHash("0x1"),
		Nonce:   4,
		Signed:  []byte{1},
		State:   EntryPrepared,
	}

	replacement := original

	replacement.Hash = common.HexToHash("0x2")
	replacement.Replaces = original.Hash
	replacement.Signed = []byte{2}
	other := original

	other.Nonce++
	other.Key = "other"
	other.Hash = common.HexToHash("0x3")

	for _, e := range []Entry{replacement, original, other} {
		if err := journal.Put(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}

	original.State = EntrySuperseded
	replacement.State = EntryFinal

	for _, e := range []Entry{original, replacement} {
		if err := journal.Put(t.Context(), e); err != nil {
			t.Fatal(err)
		}
	}

	if entry, found, err := journal.ByKey(t.Context(), original.From, original.Key); err != nil || !found || entry.Hash != original.Hash || entry.State != EntrySuperseded {
		t.Fatalf("key entry = %+v, %t, %v", entry, found, err)
	}

	if open, err := journal.Open(t.Context(), original.From); err != nil || len(open) != 1 || open[0].Hash != other.Hash {
		t.Fatalf("open entries = %+v, %v", open, err)
	}

	entries, err := journal.ByNonce(t.Context(), original.From, original.Nonce)
	if err != nil || len(entries) != 2 {
		t.Fatalf("nonce entries = %+v, %v", entries, err)
	}

	for _, e := range entries {
		if e.State != EntryFinal && e.State != EntrySuperseded {
			t.Fatalf("nonce entry = %+v", e)
		}
	}
}
