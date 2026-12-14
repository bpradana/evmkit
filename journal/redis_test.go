package journal

import (
	"encoding/json"
	"errors"
	"math"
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
	if err = rdb.Del(ctx, j.key(address), j.key(address)+":open", redisNonceKey(j.key(address), 2)).Err(); err != nil {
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

func TestRedisIndexesExistingJournal(t *testing.T) {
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

	j := Redis(rdb, "evmkit-test-index-upgrade", 1337)
	address := common.HexToAddress("0xfe")
	key := j.key(address)
	nonce := uint64(math.MaxUint64)
	ctx := t.Context()

	if err = rdb.Del(ctx, key, key+":open", redisNonceKey(key, nonce), redisNonceKey(key, nonce-1)).Err(); err != nil {
		t.Fatal(err)
	}

	open := evmkit.Entry{
		ChainID: 1337,
		From:    address,
		Key:     "legacy-payment",
		Hash:    common.HexToHash("0x12"),
		Nonce:   nonce,
		Signed:  []byte{1},
		State:   evmkit.EntryPrepared,
	}

	final := open

	final.Hash = common.HexToHash("0x34")
	final.Nonce--
	final.Key = ""
	final.State = evmkit.EntryFinal

	for _, entry := range []evmkit.Entry{open, final} {
		raw, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}

		if err = rdb.HSet(ctx, key, "entry:"+entry.Hash.Hex(), raw).Err(); err != nil {
			t.Fatal(err)
		}
	}

	if err = rdb.HSet(ctx, key, "payment:"+keyHash(open.Key), "entry:"+open.Hash.Hex()).Err(); err != nil {
		t.Fatal(err)
	}

	if entries, err := j.Open(ctx, address); err != nil || len(entries) != 1 || entries[0].Hash != open.Hash {
		t.Fatalf("upgraded open entries = %+v, %v", entries, err)
	}

	for _, want := range []evmkit.Entry{open, final} {
		entries, err := j.ByNonce(ctx, address, want.Nonce)
		if err != nil || len(entries) != 1 || entries[0].Hash != want.Hash {
			t.Fatalf("upgraded nonce %d = %+v, %v", want.Nonce, entries, err)
		}
	}

	open.State = evmkit.EntrySuperseded
	if err = j.Put(ctx, open); err != nil {
		t.Fatal(err)
	}

	if count, err := rdb.SCard(ctx, key+":open").Result(); err != nil || count != 0 {
		t.Fatalf("open index count = %d, %v", count, err)
	}

	if entry, found, err := j.ByKey(ctx, address, open.Key); err != nil || !found || entry.State != evmkit.EntrySuperseded {
		t.Fatalf("retained payment = %+v, %t, %v", entry, found, err)
	}
}
