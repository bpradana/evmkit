// Package indexer commits typed EVM event projections and checkpoints together
// in developer-owned PostgreSQL or MySQL transactions.
package indexer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

var (
	ErrBusy          = errors.New("indexer: leadership is held by another replica")
	ErrLeadership    = errors.New("indexer: leadership or checkpoint changed")
	ErrIncompatible  = errors.New("indexer: persisted chain, schema, or source configuration differs")
	ErrCanonical     = errors.New("indexer: canonical block mismatch")
	ErrFinality      = errors.New("indexer: configured finality head unavailable")
	ErrDecode        = errors.New("indexer: event cannot be decoded")
	ErrRetention     = errors.New("indexer: no canonical ancestor within rollback retention")
	ErrCommitUnknown = errors.New("indexer: database commit outcome could not be verified")
	ErrRangeDensity  = errors.New("indexer: range exceeded the log budget; narrow filters for a single dense block")
)

// Finality specifies which blocks are eligible for processing. Its zero value
// uses the chain-reported finalized block.
type Finality struct {
	mode  uint8
	depth uint64
}

var (
	// Finalized follows the RPC finalized tag.
	Finalized = Finality{}
	// Safe follows the RPC safe tag.
	Safe = Finality{
		mode: 1,
	}
)

// Confirmations requires depth blocks after an eligible block. A depth of zero
// is rejected. Confirmation depth reduces the chance of a committed reorg.
func Confirmations(depth uint64) Finality {
	return Finality{
		mode:  2,
		depth: depth,
	}
}

// Optimistic follows the latest block and requires rollback handlers.
// Retention is the maximum number of committed blocks available to roll back.
func Optimistic(retention uint64) Finality {
	return Finality{
		mode:  3,
		depth: retention,
	}
}

// Config defines an indexer identity and its synchronization policy.
type Config struct {
	Dialect           Dialect
	Name              string
	ProjectionVersion string
	Finality          Finality
	PollInterval      time.Duration
	LeaseDuration     time.Duration
	Workers           int
	RetryAttempts     int
	Logger            *slog.Logger
	// CacheLogs retains fetched logs for canonical replay until the application removes the projection.
	CacheLogs bool
	// ReplayFrom reads archived logs from a different projection with identical sources.
	ReplayFrom string
	// BlockRange enables bounded numeric-range backfills for finalized/safe, static sources.
	BlockRange int
	// RetryHandler can opt a handler failure into the bounded Run retry policy.
	RetryHandler func(error) bool
	// Observe runs inline on the caller or an RPC worker. It must be safe for
	// concurrent calls and should return promptly.
	Observe func(Observation)
}

// Observation describes one bounded-cardinality indexer measurement.
type Observation struct {
	Operation string
	Duration  time.Duration
	Count     int
	Failed    bool
}

func (i *Indexer[T]) observe(operation string, started time.Time, count int, err error) {
	if i.cfg.Observe != nil {
		i.cfg.Observe(Observation{
			Operation: operation,
			Duration:  time.Since(started),
			Count:     count,
			Failed:    err != nil,
		})
	}
}

// Checkpoint is the most recent completely committed block.
type Checkpoint struct {
	Number    uint64
	Hash      common.Hash
	UpdatedAt time.Time
}

// Status reports durable progress and observed chain lag.
type Status struct {
	Name              string
	ChainID           uint64
	ChainHead         uint64
	EligibleHead      *uint64
	Checkpoint        *Checkpoint
	LeaseHeld         bool
	Lag               uint64
	ProjectionVersion string
	Sources           json.RawMessage
	Owner             string
	LastFailure       *Failure
}

// Failure records the last error category and location without handler data.
type Failure struct {
	Category    string
	At          time.Time
	Block       *uint64
	BlockHash   common.Hash
	Transaction common.Hash
	Address     common.Address
	LogIndex    uint
	Event       string
	Handler     int
}

// Indexer owns synchronization and transaction execution for one projection.
type Indexer[T any] struct {
	client  *evmkit.Client
	db      Adapter[T]
	cfg     Config
	mu      sync.Mutex
	running bool
	sealed  bool
	sources []Source[T]
}

// New constructs a database/sql indexer.
func New(client *evmkit.Client, db *sql.DB, cfg Config) (*Indexer[*sql.Tx], error) {
	if db == nil {
		return nil, errors.New("indexer: database required")
	}

	return NewWithAdapter(client, SQL(db), cfg)
}

// NewWithAdapter constructs an indexer using a native PostgreSQL adapter.
func NewWithAdapter[T any](client *evmkit.Client, db Adapter[T], cfg Config) (*Indexer[T], error) {
	if client == nil || db == nil || cfg.Name == "" || len(cfg.Name) > 255 || len(cfg.ProjectionVersion) > 255 {
		return nil, errors.New("indexer: client and adapter required; name must be 1–255 bytes and projection version at most 255 bytes")
	}

	if cfg.Dialect != PostgreSQL && cfg.Dialect != MySQL {
		return nil, errors.New("indexer: unsupported database dialect")
	}

	if cfg.Finality.mode >= 2 && (cfg.Finality.depth == 0 || cfg.Finality.depth > math.MaxInt64) {
		return nil, errors.New("indexer: positive confirmation depth or rollback retention required")
	}

	if cfg.ReplayFrom == cfg.Name {
		return nil, errors.New("indexer: replay requires a different destination identity")
	}

	if cfg.BlockRange < 0 || cfg.BlockRange > 512 || cfg.BlockRange > 0 && cfg.Finality.mode > 1 {
		return nil, errors.New("indexer: range backfill requires finalized/safe mode and a maximum range of 512")
	}

	if cfg.PollInterval < 0 || cfg.LeaseDuration < 0 {
		return nil, errors.New("indexer: intervals must be positive")
	}

	if cfg.PollInterval == 0 {
		cfg.PollInterval = 2 * time.Second
	}

	if cfg.LeaseDuration == 0 {
		cfg.LeaseDuration = 30 * time.Second
	}

	if cfg.LeaseDuration < 3*time.Millisecond || cfg.Workers < 0 || cfg.Workers > 32 || cfg.RetryAttempts < 0 || cfg.RetryAttempts > 10 {
		return nil, errors.New("indexer: invalid lease duration, worker count or retry attempts")
	}

	if cfg.Workers == 0 {
		cfg.Workers = 4
	}

	if cfg.RetryAttempts == 0 {
		cfg.RetryAttempts = 3
	}

	return &Indexer[T]{
		client: client,
		db:     db,
		cfg:    cfg,
	}, nil
}

// Register appends contract deployments. Handler order follows registration
// order. A deployment address can be registered once with multiple handlers.
func (i *Indexer[T]) Register(sources ...Source[T]) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.sealed {
		return errors.New("indexer: registration is closed")
	}

	addresses := make(map[common.Address]bool, len(i.sources)+len(sources))
	for _, source := range i.sources {
		addresses[source.deployment.Address] = true
	}

	for _, source := range sources {
		if source.err != nil {
			return source.err
		}

		addr := source.deployment.Address
		if addr == (common.Address{}) || addresses[addr] || len(source.handlers)+len(source.discoveries) == 0 || source.deployment.StartBlock > math.MaxInt64 {
			return fmt.Errorf("indexer: invalid or duplicate deployment %s", addr)
		}

		addresses[addr] = true

		handlers := slices.Clone(source.handlers)
		for _, rule := range source.discoveries {
			if rule.match.err != nil {
				return rule.match.err
			}

			handlers = append(handlers, rule.handlers...)
		}

		for j, handler := range handlers {
			if handler.err != nil {
				return handler.err
			}

			if handler.dispatch == nil {
				return errors.New("indexer: empty subscription")
			}

			if i.cfg.Finality.mode == 3 && handler.rollback == nil {
				return fmt.Errorf("indexer: optimistic subscription %s requires rollback", handler.signature)
			}

			for _, previous := range handlers[:j] {
				if (handler.anonymous || previous.anonymous) && handler.topicCount == previous.topicCount &&
					(handler.signature != previous.signature || handler.anonymous != previous.anonymous) {
					return fmt.Errorf("indexer: ambiguous anonymous event topic layout at %s", addr)
				}
			}
		}
	}

	i.sources = append(i.sources, sources...)

	return nil
}

func (i *Indexer[T]) sourceKey() (uint64, [32]byte, []byte, error) {
	type fingerprint struct {
		Deployment Deployment
		Signature  string
		Topics     [][]common.Hash
		Anonymous  bool
		TopicCount int
		Rule       string
	}

	start := uint64(math.MaxInt64)

	key := make([]fingerprint, 0, len(i.sources))
	for _, source := range i.sources {
		start = min(start, source.deployment.StartBlock)
		for _, handler := range source.handlers {
			key = append(key, fingerprint{
				Deployment: source.deployment,
				Signature:  handler.signature,
				Topics:     handler.topics,
				Anonymous:  handler.anonymous,
				TopicCount: handler.topicCount,
			})
		}

		for j, rule := range source.discoveries {
			for _, handler := range rule.handlers {
				key = append(key, fingerprint{
					Deployment: source.deployment,
					Signature:  handler.signature,
					Topics:     handler.topics,
					Anonymous:  handler.anonymous,
					TopicCount: handler.topicCount,
					Rule:       fmt.Sprintf("%d:%s", j, rule.match.signature),
				})
			}
		}
	}

	data, err := json.Marshal(key)

	return start, sha256.Sum256(data), data, err
}

// Migrate explicitly creates the PostgreSQL metadata schema.
func (i *Indexer[T]) Migrate(ctx context.Context) error {
	return i.transact(ctx, func(_ T, q Queries) error {
		if i.cfg.Dialect == MySQL {
			return migrateMySQL(ctx, q)
		}

		if err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(687053250979150420)`); err != nil {
			return err
		}

		if err := q.Exec(ctx, `CREATE TABLE IF NOT EXISTS evmkit_indexer_checkpoints (
			name text PRIMARY KEY,
			schema_version integer NOT NULL DEFAULT 1,
			chain_id text NOT NULL,
			genesis bytea NOT NULL,
			sources bytea NOT NULL,
			source_config bytea NOT NULL,
			last_failure bytea,
			projection text NOT NULL,
			finality text NOT NULL,
			block_number bigint,
			block_hash bytea,
			updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
			owner text,
			lease_until timestamptz
		)`); err != nil {
			return err
		}

		if err := q.Exec(ctx, `CREATE TABLE IF NOT EXISTS evmkit_indexer_blocks (
			name text NOT NULL REFERENCES evmkit_indexer_checkpoints(name),
			block_number bigint NOT NULL,
			block_hash bytea NOT NULL,
			parent_hash bytea NOT NULL,
			logs bytea NOT NULL,
			PRIMARY KEY (name, block_number)
		)`); err != nil {
			return err
		}

		return q.Exec(ctx, `CREATE TABLE IF NOT EXISTS evmkit_indexer_discoveries (
			name text NOT NULL REFERENCES evmkit_indexer_checkpoints(name),
			address bytea NOT NULL,
			factory integer NOT NULL,
			rule integer NOT NULL,
			start_block bigint NOT NULL,
			block_hash bytea NOT NULL,
			log_index bigint NOT NULL,
			PRIMARY KEY (name, address)
		)`)
	})
}

// Run synchronizes continuously until cancellation or a processing failure.
func (i *Indexer[T]) Run(ctx context.Context) error {
	return i.run(ctx, true, nil)
}

// Sync processes through the eligible head captured at the start of this call.
func (i *Indexer[T]) Sync(ctx context.Context) error {
	return i.run(ctx, false, nil)
}

// SyncTo processes up to an explicit inclusive target. The target must
// already be eligible under the configured finality policy.
func (i *Indexer[T]) SyncTo(ctx context.Context, target uint64) error {
	return i.run(ctx, false, &target)
}

func (i *Indexer[T]) run(ctx context.Context, continuous bool, target *uint64) (result error) {
	i.mu.Lock()
	if i.running || len(i.sources) == 0 {
		i.mu.Unlock()
		return errors.New("indexer: already running or no sources registered")
	}

	i.running, i.sealed = true, true
	i.mu.Unlock()

	defer func() {
		i.mu.Lock()
		i.running = false
		i.mu.Unlock()

		if err := ctx.Err(); result != nil && err != nil && !errors.Is(result, err) {
			// A provider may surface cancellation as a generic RPC error.
			result = errors.Join(err, result)
		}
	}()

	if i.cfg.BlockRange > 0 && (i.hasDiscovery() || i.cfg.ReplayFrom != "") {
		return errors.New("indexer: range backfill requires static subscriptions and RPC fetches")
	}

	if i.cfg.ReplayFrom != "" && (continuous || i.hasDiscovery()) {
		return errors.New("indexer: cached replay requires Sync and static sources")
	}

	start, fingerprint, sources, err := i.sourceKey()
	if err != nil {
		return err
	}

	genesis, err := i.header(ctx, 0)
	if err != nil {
		return fmt.Errorf("indexer: read genesis: %w", err)
	}

	if i.cfg.ReplayFrom != "" {
		if err := i.validateReplay(ctx, genesis.Hash(), fingerprint); err != nil {
			return err
		}
	}

	owner := newOwner()

	defer func() {
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()

		result = errors.Join(result, i.release(releaseCtx, owner))
	}()

	step := func() error {
		started := time.Now()
		checkpoint, err := i.claim(ctx, owner, genesis.Hash(), fingerprint, sources)
		i.observe("leadership", started, 1, err)

		if err != nil {
			return err
		}

		err = i.sync(ctx, start, owner, checkpoint, target)
		if err != nil && !errors.Is(err, ErrLeadership) && ctx.Err() == nil {
			err = errors.Join(err, i.recordFailure(ctx, owner, err))
		}

		return err
	}
	if !continuous {
		return step()
	}

	for _, err := range i.client.HeadChanges(ctx, min(i.cfg.PollInterval, i.cfg.LeaseDuration/3)) {
		if err != nil {
			return err
		}

		err = i.retry(ctx, step)
		if err != nil && !errors.Is(err, ErrBusy) && !errors.Is(err, ErrLeadership) {
			return err
		}
	}

	return ctx.Err()
}

// Status reads progress without acquiring leadership or modifying metadata.
func (i *Indexer[T]) Status(ctx context.Context) (Status, error) {
	status := Status{
		Name:    i.cfg.Name,
		ChainID: i.client.ChainID(),
	}

	var err error

	status.ChainHead, status.EligibleHead, err = i.head(ctx)
	if err != nil {
		return status, err
	}

	genesis, err := i.header(ctx, 0)
	if err != nil {
		return status, err
	}

	err = i.transact(ctx, func(_ T, q Queries) error {
		var (
			compatible  bool
			lastFailure []byte
		)

		err := q.QueryRow(ctx, `SELECT schema_version=1 AND chain_id=$2 AND genesis=$3, projection, source_config,
			COALESCE(owner, ''), last_failure FROM evmkit_indexer_checkpoints WHERE name=$1`,
			i.cfg.Name, strconv.FormatUint(status.ChainID, 10), genesis.Hash().Bytes()).
			Scan(&compatible, &status.ProjectionVersion, &status.Sources, &status.Owner, &lastFailure)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}

		if err != nil {
			return err
		}

		if !compatible {
			return ErrIncompatible
		}

		if len(lastFailure) > 0 {
			if err := json.Unmarshal(lastFailure, &status.LastFailure); err != nil {
				return err
			}
		}

		status.Checkpoint, status.LeaseHeld, err = i.readCheckpoint(ctx, q)

		return err
	})

	if status.EligibleHead != nil && status.Checkpoint != nil && *status.EligibleHead > status.Checkpoint.Number {
		status.Lag = *status.EligibleHead - status.Checkpoint.Number
	}

	return status, err
}

// WaitForBlock waits for the named projection to commit the given height.
func (i *Indexer[T]) WaitForBlock(ctx context.Context, number uint64) error {
	_, err := i.waitCheckpoint(ctx, number)

	return err
}

func (i *Indexer[T]) waitCheckpoint(ctx context.Context, number uint64) (*Checkpoint, error) {
	genesis, err := i.header(ctx, 0)
	if err != nil {
		return nil, err
	}

	for {
		var checkpoint *Checkpoint

		err := i.transact(ctx, func(_ T, q Queries) error {
			var compatible bool

			err := q.QueryRow(ctx, `SELECT schema_version=1 AND chain_id=$2 AND genesis=$3
				FROM evmkit_indexer_checkpoints WHERE name=$1`,
				i.cfg.Name, strconv.FormatUint(i.client.ChainID(), 10), genesis.Hash().Bytes()).Scan(&compatible)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}

			if err != nil {
				return err
			}

			if !compatible {
				return ErrIncompatible
			}

			checkpoint, _, err = i.readCheckpoint(ctx, q)

			return err
		})
		if err != nil {
			return nil, err
		}

		if checkpoint != nil && checkpoint.Number >= number {
			return checkpoint, nil
		}

		timer := time.NewTimer(i.cfg.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

// ProcessingError identifies the log and handler that caused a rollback.
type ProcessingError struct {
	Name      string
	Signature string
	Log       types.Log
	Handler   int
	Cause     error
}

func (e *ProcessingError) Error() string {
	return fmt.Sprintf("indexer %q: %s handler %d at block %d (%s), transaction %s log %d at %s: %v",
		e.Name, e.Signature, e.Handler, e.Log.BlockNumber, e.Log.BlockHash, e.Log.TxHash, e.Log.Index, e.Log.Address, e.Cause)
}

func (e *ProcessingError) Unwrap() error {
	return e.Cause
}

// WaitForBlockHash waits for coverage of a block and verifies its canonical
// hash. A subsequent reorganization can still invalidate the result.
func (i *Indexer[T]) WaitForBlockHash(ctx context.Context, number uint64, hash common.Hash) error {
	checkpoint, err := i.waitCheckpoint(ctx, number)
	if err != nil {
		return err
	}

	header, err := i.header(ctx, number)
	if err != nil {
		return err
	}

	if header.Hash() != hash {
		return fmt.Errorf("%w: block %d has hash %s, expected %s", ErrCanonical, number, header.Hash(), hash)
	}

	if number == checkpoint.Number {
		if hash != checkpoint.Hash {
			return ErrCanonical
		}

		return nil
	}

	tip, err := i.header(ctx, checkpoint.Number)
	if err != nil {
		return err
	}

	if tip.Hash() != checkpoint.Hash {
		return fmt.Errorf("%w: block %d is outside the committed canonical history", ErrCanonical, number)
	}

	return nil
}
