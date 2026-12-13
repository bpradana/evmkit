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
