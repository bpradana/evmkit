// Package redisnonce provides an evmkit nonce manager backed by Redis.
package redisnonce

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/nonce"
	"github.com/ethereum/go-ethereum/common"
	"github.com/redis/go-redis/v9"
)

type redisManager struct {
	client *redis.Client
	source nonce.Source
	prefix string
}

// New coordinates nonces between processes for the same chain and signing
// account. Use a dedicated prefix per chain and a shared durable journal.
// A crash between reservation and signing can require nonce reconciliation.
func New(client *redis.Client, prefix string, source nonce.Source) evmkit.NonceManager {
	return &redisManager{
		client,
		source,
		prefix,
	}
}

func (m *redisManager) keys(a common.Address) []string {
	key := m.prefix + ":nonce:{" + a.Hex() + "}"
	return []string{key, key + ":free"}
}

const allocateRedis = `
local floor = tonumber(ARGV[1])
local next = tonumber(redis.call('GET', KEYS[1]) or ARGV[1])
if floor > next then next = floor end
if next >= 9007199254740991 then return -1 end
redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', '(' .. ARGV[1])
local free = redis.call('ZPOPMIN', KEYS[2], 1)
if #free ~= 0 then return tonumber(free[1]) end
redis.call('SET', KEYS[1], string.format('%.0f', next + 1))
return next`

func (m *redisManager) Next(ctx context.Context, a common.Address) (uint64, error) {
	pending, err := m.source.PendingNonceAt(ctx, a)
	if err != nil {
		return 0, err
	}

	if pending >= 9007199254740991 {
		return 0, errors.New("nonce: Redis nonce exceeds the exact integer range")
	}

	keys := m.keys(a)

	conn := m.client.Conn()
	defer func() {
		_ = conn.Close()
	}()

	n, err := conn.Eval(ctx, allocateRedis, keys, strconv.FormatUint(pending, 10)).Int64()
	if err != nil {
		return 0, err
	}

	if n < 0 {
		return 0, errors.New("nonce: Redis nonce exceeds the exact integer range")
	}

	timeout := int64(5000)
	if deadline, ok := ctx.Deadline(); ok {
		timeout = max(1, min(timeout, time.Until(deadline).Milliseconds()))
	}

	durable, err := conn.Do(ctx, "WAITAOF", 1, 0, timeout).Int64Slice()
	if err != nil {
		return 0, err
	}

	if len(durable) != 2 || durable[0] != 1 {
		return 0, errors.New("nonce: failed to confirm Redis AOF durability")
	}

	return uint64(n), nil
}

func (m *redisManager) Done(a common.Address, n uint64, signed bool) {
	if signed || n >= 9007199254740991 {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	// An error leaves a recoverable gap instead of risking a duplicate nonce.
	_ = m.client.ZAdd(ctx, m.keys(a)[1], redis.Z{
		Score:  float64(n),
		Member: strconv.FormatUint(n, 10),
	}).Err()
}
