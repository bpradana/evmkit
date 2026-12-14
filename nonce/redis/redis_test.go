package redisnonce

import (
	"context"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/redis/go-redis/v9"
)

type nonceSource struct {
	value uint64
}

func (s *nonceSource) PendingNonceAt(ctx context.Context, _ common.Address) (uint64, error) {
	return s.value, ctx.Err()
}

func TestRedisBoundedIntegerNonce(t *testing.T) {
	m := New(nil, "evmkit-test", &nonceSource{
		value: 9007199254740991,
	})
	if _, err := m.Next(t.Context(), common.Address{}); err == nil {
		t.Fatal("Redis accepted a nonce outside the integer bound")
	}
}

func TestRedisCoordinatesAllocationsAcrossManagers(t *testing.T) {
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

	const prefix = "evmkit-test-nonce"

	source := &nonceSource{
		value: 10,
	}
	address := common.HexToAddress("0xa")
	first := New(rdb, prefix, source)
	second := New(rdb, prefix, source)

	keys := first.(*redisManager).keys(address)
	if err = rdb.Del(t.Context(), keys...).Err(); err != nil {
		t.Fatal(err)
	}

	n, err := first.Next(t.Context(), address)
	if n != 10 || err != nil {
		t.Fatalf("first = %d, %v", n, err)
	}

	next, err := second.Next(t.Context(), address)
	if next != 11 || err != nil {
		t.Fatalf("second = %d, %v", next, err)
	}

	first.Done(address, n, false)
	second.Done(address, next, true)

	if n, err = second.Next(t.Context(), address); n != 10 || err != nil {
		t.Fatalf("unsigned reuse = %d, %v", n, err)
	}

	if n, err = first.Next(t.Context(), address); n != 12 || err != nil {
		t.Fatalf("signed nonce reused: %d, %v", n, err)
	}
}
