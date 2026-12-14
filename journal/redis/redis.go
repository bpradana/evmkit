// Package redisjournal provides an AOF-backed evmkit journal.
package redisjournal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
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

// New creates a journal using a dedicated prefix and chain ID. Configure
// Redis persistence and backups for the required recovery guarantees.
func New(client *redis.Client, prefix string, chainID uint64) *RedisStore {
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

func redisNonceKey(key string, nonce uint64) string {
	return key + ":nonce:" + strconv.FormatUint(nonce, 10)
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
redis.call('SADD', KEYS[2], ARGV[1])
if body.State == 'final' or body.State == 'superseded' then
    redis.call('SREM', KEYS[3], ARGV[1])
else
    redis.call('SADD', KEYS[3], ARGV[1])
end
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

	sender := s.key(e.From)

	wrote, err := conn.Eval(ctx, putRedis, []string{sender, redisNonceKey(sender, e.Nonce), sender + ":open"}, "entry:"+e.Hash.Hex(), payload, key).Int()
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
	key := s.key(from)

	entries, err := s.entries(ctx, key, key+":open")
	if err != nil {
		return nil, err
	}

	// An entry may settle between the set lookup and the hash lookup.
	open := entries[:0]
	for _, e := range entries {
		if e.State != evmkit.EntryFinal && e.State != evmkit.EntrySuperseded {
			open = append(open, e)
		}
	}

	return open, nil
}

// ByNonce returns all stored attempts for one nonce, including final entries.
func (s *RedisStore) ByNonce(ctx context.Context, from common.Address, nonce uint64) ([]evmkit.Entry, error) {
	key := s.key(from)
	return s.entries(ctx, key, redisNonceKey(key, nonce))
}

// Older stores contain only the entry hash. Build the indexes once, atomically
// with respect to Put. Read the nonce as a string to keep all 64 bits.
var indexRedis = redis.NewScript(`
if redis.call('HEXISTS', KEYS[1], 'indexed:v1') == 1 then return 1 end
local values = redis.call('HGETALL', KEYS[1])
for i = 1, #values, 2 do
    local field = values[i]
    if string.sub(field, 1, 6) == 'entry:' then
        local raw = values[i + 1]
        local body = cjson.decode(raw)
        local nonce = string.match(raw, '"Nonce"%s*:%s*(%d+)')
        if not nonce then return redis.error_reply('invalid journal nonce') end
        redis.call('SADD', KEYS[1] .. ':nonce:' .. nonce, field)
        if body.State ~= 'final' and body.State ~= 'superseded' then
            redis.call('SADD', KEYS[2], field)
        end
    end
end
redis.call('HSET', KEYS[1], 'indexed:v1', '1')
return 1`)

func (s *RedisStore) entries(ctx context.Context, key, index string) ([]evmkit.Entry, error) {
	if s.client == nil {
		return nil, errors.New("journal: missing Redis client")
	}

	if err := indexRedis.Run(ctx, s.client, []string{key, key + ":open"}).Err(); err != nil {
		return nil, err
	}

	fields, err := s.client.SMembers(ctx, index).Result()
	if err != nil || len(fields) == 0 {
		return nil, err
	}

	values, err := s.client.HMGet(ctx, key, fields...).Result()
	if err != nil {
		return nil, err
	}

	entries := make([]evmkit.Entry, 0, len(values))
	for _, value := range values {
		raw, ok := value.(string)
		if !ok {
			return nil, errors.New("journal: missing indexed Redis entry")
		}

		var entry evmkit.Entry
		if err = json.Unmarshal([]byte(raw), &entry); err != nil {
			return nil, err
		}

		entries = append(entries, entry)
	}

	return entries, nil
}

func keyHash(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}
