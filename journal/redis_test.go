package journal

import (
	"errors"
	"os"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
	"github.com/redis/go-redis/v9"
)

func TestRedisScopesEntriesToChain(t *testing.T) {
	store := Redis(nil, "", 1337)
	if store.prefix != "evmkit" {
		t.Fatalf("default prefix = %q", store.prefix)
	}

	if err := store.Put(t.Context(), evmkit.Entry{
		ChainID: 1,
	}); !errors.Is(err, evmkit.ErrWrongChain) {
		t.Fatalf("chain error = %v", err)
	}

	if err := store.Put(t.Context(), evmkit.Entry{
		ChainID: 1337,
	}); err == nil {
		t.Fatal("nil Redis client accepted")
	}
}

func TestRedisDurableStateTransitions(t *testing.T) {
	url := os.Getenv("EVM_TEST_REDIS")
	if url == "" {
		t.Skip("set EVM_TEST_REDIS to a Redis 7.2+ instance with AOF enabled")
	}

	opts, err := redis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}

	rdb := redis.NewClient(opts)

	t.Cleanup(func() {
		_ = rdb.Close()
	})

	j := Redis(rdb, "evmkit-test-journal", 1337)
	ctx := t.Context()

	address := common.HexToAddress("0xff")
	if err = rdb.Del(ctx, j.key(address)).Err(); err != nil {
		t.Fatal(err)
	}

	e := evmkit.Entry{
		ChainID: 1337,
		From:    address,
		Key:     "payment",
		Hash:    common.HexToHash("0x1"),
		Nonce:   2,
		Signed:  []byte{1},
		State:   evmkit.EntryPrepared,
	}
	if err = j.Put(ctx, e); err != nil {
		t.Fatal(err)
	}

	stored, ok, err := j.ByKey(ctx, address, e.Key)
	if err != nil || !ok || stored.Hash != e.Hash || stored.Signed[0] != 1 {
		t.Fatalf("stored = %+v, %t, %v", stored, ok, err)
	}

	other := e

	other.Hash = common.HexToHash("0x2")
	if err = j.Put(ctx, other); !errors.Is(err, evmkit.ErrKeyReused) {
		t.Fatalf("conflict = %v", err)
	}

	e.State = evmkit.EntryFinal
	if err = j.Put(ctx, e); err != nil {
		t.Fatal(err)
	}

	if open, err := j.Open(ctx, address); err != nil || len(open) != 0 {
		t.Fatalf("open = %+v, %v", open, err)
	}

	if history, err := j.ByNonce(ctx, address, 2); err != nil || len(history) != 1 || history[0].State != evmkit.EntryFinal {
		t.Fatalf("history = %+v, %v", history, err)
	}
}
