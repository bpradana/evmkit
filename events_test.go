package evmkit

import (
	"context"
	"errors"
	"math/big"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestEventHistoryPagesAndResumesInOrder(t *testing.T) {
	hash := common.HexToHash("0x99")
	addr := common.HexToAddress("0xa")

	var queries atomic.Int32

	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		switch r.Method {
		case "eth_blockNumber":
			return "0x7", nil
		case "eth_getLogs":
			n := queries.Add(1)
			if n == 1 {
				return &wireError{
					Code:    -32005,
					Message: "query returned too many results",
				}, nil
			}

			query := r.Params[0].(map[string]any)
			if query["fromBlock"] != "0x2" || query["toBlock"] != "0x7" {
				t.Errorf("bounds = %v", query)
			}

			return []types.Log{
				{
					Address:     addr,
					BlockHash:   hash,
					BlockNumber: 3,
					Index:       2,
					Topics:      []common.Hash{},
				},
				{
					Address:     addr,
					BlockHash:   hash,
					BlockNumber: 2,
					Index:       1,
					Topics:      []common.Hash{},
				},
				{
					Address:     addr,
					BlockHash:   hash,
					BlockNumber: 2,
					Index:       0,
					Topics:      []common.Hash{},
				},
			}, nil
		default:
			return nil, errors.New("unexpected RPC method")
		}
	})
	s := c.Events(t.Context(), ethereum.FilterQuery{
		Addresses: []common.Address{addr},
	}).Resume(Cursor{
		Block: 2,
		Index: 0,
		Hash:  hash,
	})

	var got []Cursor

	for l, err := range s.Between(2, Latest) {
		if err != nil {
			t.Fatal(err)
		}

		got = append(got, l.Cursor())
	}

	if len(got) != 2 || got[0].Block != 2 || got[0].Index != 1 || got[1].Block != 3 || queries.Load() != 2 {
		t.Fatalf("logs = %+v; queries = %d", got, queries.Load())
	}
}

func TestEventWatchStopsOnBreak(t *testing.T) {
	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		if r.Method == "eth_blockNumber" {
			return "0x1", nil
		}

		return []types.Log{{
			BlockNumber: 1,
			Topics:      []common.Hash{},
		}}, nil
	})
	count := 0

	for l, err := range c.Events(t.Context(), ethereum.FilterQuery{}).From(1).Watch() {
		if err != nil || l.BlockNumber != 1 {
			t.Fatalf("watch = %+v, %v", l, err)
		}

		count++

		break
	}

	if count != 1 {
		t.Fatalf("received %d events", count)
	}

	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestChannelAndBindingSubscriptionShutDown(t *testing.T) {
	start := make(chan struct{}, 1)
	c := clientFor(t, func(ctx context.Context, _ string, req wireRequest) (any, error) {
		switch req.Method {
		case "eth_blockNumber":
			select {
			case start <- struct{}{}:
			default:
			}

			return "0x2", nil
		case "eth_getLogs":
			return []types.Log{
				{
					BlockNumber: 2,
					Topics:      []common.Hash{},
					Data:        []byte{1},
				},
			}, nil
		default:
			return nil, ctx.Err()
		}
	})

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	results := c.Events(ctx, ethereum.FilterQuery{}).From(2).Chan(ctx, 1)
	select {
	case got := <-results:
		if got.Err != nil || got.Log.BlockNumber != 2 {
			t.Fatalf("channel event = %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("log channel did not yield")
	}

	cancel()

	select {
	case _, ok := <-results:
		if ok {
			t.Fatal("expected closed channel")
		}
	case <-time.After(time.Second):
		t.Fatal("log channel did not close")
	}

	empty := make(chan types.Log)

	sub, err := c.SubscribeFilterLogs(t.Context(), ethereum.FilterQuery{}, empty)
	if err != nil {
		t.Fatal(err)
	}

	sub.Unsubscribe()

	if err = c.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := c.SubscribeFilterLogs(t.Context(), ethereum.FilterQuery{}, empty); !errors.Is(err, ErrClosed) {
		t.Fatalf("subscribe after close = %v", err)
	}
}

func TestUnconfirmedLogsReportCanonicalRemoval(t *testing.T) {
	changed := &types.Header{
		Number:     big.NewInt(4),
		Difficulty: big.NewInt(1),
		Extra:      []byte{1},
	}
	c := clientFor(t, func(_ context.Context, _ string, req wireRequest) (any, error) {
		if req.Method != "eth_getBlockByNumber" {
			t.Errorf("unexpected method %s", req.Method)
		}

		return changed, nil
	})
	old := Log{
		Log: types.Log{
			BlockNumber: 4,
			BlockHash:   common.HexToHash("0x1"),
		},
	}
	seen := map[uint64]watchedBlock{
		4: {
			hash: old.BlockHash,
			logs: []Log{old},
		},
	}

	var removed []Log

	ok := c.Events(t.Context(), ethereum.FilterQuery{}).Unconfirmed().recheck(t.Context(), 4, seen, func(log Log, err error) bool {
		if err != nil {
			t.Fatal(err)
		}

		removed = append(removed, log)

		return true
	})
	if !ok || len(removed) != 1 || !removed[0].Removed || len(seen) != 0 {
		t.Fatalf("removals = %+v, seen = %+v, completed = %t", removed, seen, ok)
	}
}

func TestUnconfirmedWatchRetriesPageChangedDuringGetLogs(t *testing.T) {
	old := &types.Header{
		Number:     big.NewInt(4),
		Difficulty: big.NewInt(1),
		Extra:      []byte{1},
	}
	current := types.CopyHeader(old)
	current.Extra = []byte{2}

	var queries atomic.Int32

	c := clientFor(t, func(_ context.Context, _ string, req wireRequest) (any, error) {
		switch req.Method {
		case "eth_blockNumber":
			return "0x4", nil
		case "eth_getBlockByNumber":
			if queries.Load() == 0 {
				return old, nil
			}

			return current, nil
		case "eth_getLogs":
			hash := current.Hash()
			if queries.Add(1) == 1 {
				hash = old.Hash()
			}

			return []types.Log{
				{
					BlockNumber: 4,
					BlockHash:   hash,
					Topics:      []common.Hash{},
				},
			}, nil
		default:
			return nil, errors.New("unexpected RPC method")
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	for l, err := range c.Events(ctx, ethereum.FilterQuery{}).From(4).Unconfirmed().Watch() {
		if err != nil || l.Removed || l.BlockHash != current.Hash() || queries.Load() != 2 {
			t.Fatalf("watch log = %+v, %v; queries = %d", l, err, queries.Load())
		}

		return
	}

	t.Fatal("Watch did not deliver a canonical log")
}

func TestWatchEmitsRemovalAndReplacementLog(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	old := &types.Header{
		Number:     big.NewInt(4),
		Difficulty: big.NewInt(1),
		Extra:      []byte{0x01},
	}
	replaced := &types.Header{
		Number:     big.NewInt(4),
		Difficulty: big.NewInt(1),
		Extra:      []byte{0x02},
	}
	current := old

	c := clientFor(t, func(_ context.Context, _ string, r wireRequest) (any, error) {
		switch r.Method {
		case "eth_blockNumber":
			return "0x4", nil
		case "eth_getBlockByNumber":
			return current, nil
		case "eth_getLogs":
			return []types.Log{
				{
					BlockNumber: 4,
					BlockHash:   current.Hash(),
					Topics:      []common.Hash{},
				},
			}, nil
		default:
			return nil, errors.New("unexpected RPC method")
		}
	})

	var logs []Log

	for event, err := range c.Events(ctx, ethereum.FilterQuery{}).From(4).Unconfirmed().Watch() {
		if err != nil {
			t.Fatal(err)
		}

		logs = append(logs, event)
		if len(logs) == 3 {
			break
		}

		current = replaced
	}

	if len(logs) != 3 || logs[0].BlockHash != old.Hash() || !logs[1].Removed || logs[1].BlockHash != old.Hash() ||
		logs[2].Removed || logs[2].BlockHash != replaced.Hash() {
		t.Fatalf("logs = %+v", logs)
	}
}
