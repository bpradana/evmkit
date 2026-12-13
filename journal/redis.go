package journal

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
	"github.com/redis/go-redis/v9"
)

// RedisStore is a chain-scoped Redis journal. It requires Redis 7.2+ with AOF
// enabled and waits for a local AOF fsync before Put can succeed.
type RedisStore struct {
	client *redis.Client
	prefix string
	chain  uint64
}

var _ evmkit.Journal = (*RedisStore)(nil)

// Redis creates a journal using a dedicated prefix and chain ID. Configure
// Redis persistence and backups for the required recovery guarantees.
func Redis(client *redis.Client, prefix string, chainID uint64) *RedisStore {
	if prefix == "" {
		prefix = "evmkit"
	}

	return &RedisStore{
		client,
		prefix,
		chainID,
	}
}

func (s *RedisStore) key(from common.Address) string {
	return s.prefix + ":journal:" + strconv.FormatUint(s.chain, 10) + ":" + from.Hex()
}

const putRedis = `
local body = cjson.decode(ARGV[2])
local old_raw = redis.call('HGET', KEYS[1], ARGV[1])
if old_raw then
    local old = cjson.decode(old_raw)
    if old.Key ~= "" and body.Key ~= "" and old.Key ~= body.Key then return 0 end
    if old.State == "final" or old.State == "superseded" or (old.Key ~= "" and body.Key == "") then redis.call("HINCRBY", KEYS[1], "durability", 1); return 1 end
end
if ARGV[3] ~= "" then
    local key = redis.call('HGET', KEYS[1], ARGV[3])
    if key and key ~= ARGV[1] then return 0 end
    redis.call('HSET', KEYS[1], ARGV[3], ARGV[1])
end
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
redis.call('HINCRBY', KEYS[1], 'durability', 1)
return 1`

// Put records an entry atomically and confirms its local AOF persistence.
func (s *RedisStore) Put(ctx context.Context, e evmkit.Entry) error {
	if e.ChainID != s.chain {
		return evmkit.ErrWrongChain
	}

	if s.client == nil {
		return errors.New("journal: missing Redis client")
	}

	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}

	key := ""
	if e.Key != "" && e.Replaces == (common.Hash{}) {
		key = "payment:" + keyHash(e.Key)
	}

	conn := s.client.Conn()
	defer func() {
		_ = conn.Close()
	}()

	wrote, err := conn.Eval(ctx, putRedis, []string{s.key(e.From)}, "entry:"+e.Hash.Hex(), payload, key).Int()
	if err != nil {
		return err
	}

	if wrote != 1 {
		return evmkit.ErrKeyReused
	}

	timeout := int64(5000)
	if deadline, ok := ctx.Deadline(); ok {
		timeout = max(1, min(timeout, time.Until(deadline).Milliseconds()))
	}

	persisted, err := conn.Do(ctx, "WAITAOF", 1, 0, timeout).Int64Slice()
	if err != nil {
		return err
	}

	if len(persisted) != 2 || persisted[0] != 1 {
		return errors.New("journal: Redis AOF durability was not confirmed")
	}

	return nil
}

// ByKey returns the original payment associated with an application key.
func (s *RedisStore) ByKey(ctx context.Context, from common.Address, key string) (evmkit.Entry, bool, error) {
	var e evmkit.Entry

	hash, err := s.client.HGet(ctx, s.key(from), "payment:"+keyHash(key)).Result()
	if errors.Is(err, redis.Nil) {
		return e, false, nil
	}

	if err != nil {
		return e, false, err
	}

	raw, err := s.client.HGet(ctx, s.key(from), hash).Bytes()
	if err != nil {
		return e, false, err
	}

	err = json.Unmarshal(raw, &e)

	return e, err == nil, err
}

// Open returns outstanding signed entries for an account.
func (s *RedisStore) Open(ctx context.Context, from common.Address) ([]evmkit.Entry, error) {
	return s.entries(ctx, from, func(e evmkit.Entry) bool {
		return e.State != evmkit.EntryFinal && e.State != evmkit.EntrySuperseded
	})
}

// ByNonce returns all stored attempts for one nonce, including final entries.
func (s *RedisStore) ByNonce(ctx context.Context, from common.Address, nonce uint64) ([]evmkit.Entry, error) {
	return s.entries(ctx, from, func(e evmkit.Entry) bool {
		return e.Nonce == nonce
	})
}

func (s *RedisStore) entries(ctx context.Context, from common.Address, include func(evmkit.Entry) bool) ([]evmkit.Entry, error) {
	values, err := s.client.HGetAll(ctx, s.key(from)).Result()
	if err != nil {
		return nil, err
	}

	var entries []evmkit.Entry

	for k, raw := range values {
		if !strings.HasPrefix(k, "entry:") {
			continue
		}

		var entry evmkit.Entry
		if err = json.Unmarshal([]byte(raw), &entry); err != nil {
			return nil, err
		}

		if include(entry) {
			entries = append(entries, entry)
		}
	}

	return entries, nil
}
