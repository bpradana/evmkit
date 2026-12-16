package indexer

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Row is the scanner returned by an adapter's SQL metadata queries.
type Row interface {
	Scan(...any) error
}

// Queries executes SQL metadata commands on the handler's transaction.
type Queries interface {
	Exec(context.Context, string, ...any) error
	QueryRow(context.Context, string, ...any) Row
}

// Adapter owns the native SQL transaction lifecycle. Both callback
// arguments must use the same underlying transaction. Run the callback once,
// commit only on nil, and preserve context and database errors. Normalize a
// query with no rows to sql.ErrNoRows and allow errors.Is to match it.
type Adapter[T any] interface {
	Transact(context.Context, func(T, Queries) error) error
}

type sqlAdapter struct {
	db *sql.DB
}

// SQL adapts an application-owned PostgreSQL or MySQL database/sql pool.
func SQL(db *sql.DB) Adapter[*sql.Tx] {
	return sqlAdapter{
		db: db,
	}
}

func (a sqlAdapter) Transact(ctx context.Context, apply func(*sql.Tx, Queries) error) error {
	if a.db == nil {
		return errors.New("indexer: a database is required")
	}

	tx, err := a.db.BeginTx(ctx, &sql.TxOptions{
		Isolation: sql.LevelReadCommitted,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if err := apply(tx, sqlQueries{
		tx: tx,
	}); err != nil {
		return err
	}

	return tx.Commit()
}

type sqlQueries struct {
	tx *sql.Tx
}

func (q sqlQueries) Exec(ctx context.Context, query string, args ...any) error {
	_, err := q.tx.ExecContext(ctx, query, args...)
	return err
}

func (q sqlQueries) QueryRow(ctx context.Context, query string, args ...any) Row {
	return q.tx.QueryRowContext(ctx, query, args...)
}

func newOwner() string {
	return rand.Text()
}

func scanCheckpoint(height sql.NullInt64, hash []byte, updated time.Time) (*Checkpoint, error) {
	if !height.Valid && len(hash) == 0 {
		return nil, nil
	}

	if !height.Valid || height.Int64 < 0 || len(hash) != common.HashLength {
		return nil, ErrIncompatible
	}

	return &Checkpoint{
		Number:    uint64(height.Int64),
		Hash:      common.BytesToHash(hash),
		UpdatedAt: updated,
	}, nil
}

func (i *Indexer[T]) readCheckpoint(ctx context.Context, q Queries) (*Checkpoint, bool, error) {
	var (
		number  sql.NullInt64
		hash    []byte
		updated time.Time
		held    bool
	)

	err := q.QueryRow(ctx, `SELECT block_number, block_hash, updated_at,
		COALESCE(lease_until > clock_timestamp(), false) FROM evmkit_indexer_checkpoints WHERE name=$1`, i.cfg.Name).
		Scan(&number, &hash, &updated, &held)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	checkpoint, err := scanCheckpoint(number, hash, updated)

	return checkpoint, held, err
}

func (i *Indexer[T]) claim(ctx context.Context, owner string, genesis common.Hash, fingerprint [32]byte, sources []byte) (*Checkpoint, error) {
	var checkpoint *Checkpoint

	chain := strconv.FormatUint(i.client.ChainID(), 10)
	finality := fmt.Sprintf("%d/%d/%t", i.cfg.Finality.mode, i.cfg.Finality.depth, i.cfg.CacheLogs)
	err := i.transact(ctx, func(_ T, q Queries) error {
		insert := `INSERT INTO evmkit_indexer_checkpoints(name, chain_id, genesis, sources, source_config, projection, finality)
			VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (name) DO NOTHING`
		if i.cfg.Dialect == MySQL {
			insert = `INSERT INTO evmkit_indexer_checkpoints(name, chain_id, genesis, sources, source_config, projection, finality)
				VALUES ($1,$2,$3,$4,$5,$6,$7) ON DUPLICATE KEY UPDATE name=name`
		}

		if err := q.Exec(ctx, insert, i.cfg.Name, chain, genesis[:], fingerprint[:], sources, i.cfg.ProjectionVersion, finality); err != nil {
			return err
		}

		var (
			compatible bool
			held       bool
		)

		err := q.QueryRow(ctx, `SELECT schema_version = 1 AND chain_id=$2 AND genesis=$3 AND sources=$4 AND projection=$5 AND finality=$6,
			COALESCE(owner <> $7 AND lease_until > clock_timestamp(), false)
			FROM evmkit_indexer_checkpoints WHERE name=$1 FOR UPDATE`,
			i.cfg.Name, chain, genesis[:], fingerprint[:], i.cfg.ProjectionVersion, finality, owner).Scan(&compatible, &held)
		if err != nil {
			return err
		}

		if !compatible {
			return ErrIncompatible
		}

		if held {
			return ErrBusy
		}

		if err := q.Exec(ctx, `UPDATE evmkit_indexer_checkpoints SET owner=$2,
			lease_until=clock_timestamp() + $3 * interval '1 millisecond' WHERE name=$1`,
			i.cfg.Name, owner, i.cfg.LeaseDuration.Milliseconds()); err != nil {
			return err
		}

		checkpoint, _, err = i.readCheckpoint(ctx, q)

		return err
	})

	return checkpoint, err
}

func (i *Indexer[T]) release(ctx context.Context, owner string) error {
	return i.transact(ctx, func(_ T, q Queries) error {
		return q.Exec(ctx, `UPDATE evmkit_indexer_checkpoints SET owner=NULL, lease_until=NULL
			WHERE name=$1 AND owner=$2`, i.cfg.Name, owner)
	})
}

func (i *Indexer[T]) apply(ctx context.Context, owner string, previous *Checkpoint, block *types.Header, events []types.Log, sources []Source[T], created []discovered) error {
	var callbackCompleted bool

	err := i.transact(ctx, func(tx T, q Queries) error {
		if err := i.lockCheckpoint(ctx, q, owner, previous); err != nil {
			return err
		}

		for _, record := range created {
			if err := q.Exec(ctx, `INSERT INTO evmkit_indexer_discoveries
				(name, address, factory, rule, start_block, block_hash, log_index) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
				i.cfg.Name, record.Address[:], record.Factory, record.Rule, int64(record.StartBlock), record.BlockHash[:], int64(record.LogIndex)); err != nil {
				return err
			}
		}

		if err := i.dispatch(ctx, tx, events, sources); err != nil {
			return err
		}

		hashID := block.Hash()
		if i.cfg.Finality.mode == 3 || i.cfg.CacheLogs {
			if err := i.recordBlock(ctx, q, block, events); err != nil {
				return err
			}
		}

		err := q.Exec(ctx, `UPDATE evmkit_indexer_checkpoints SET block_number=$2, block_hash=$3, updated_at=clock_timestamp(),
			lease_until=clock_timestamp() + $4 * interval '1 millisecond' WHERE name=$1`,
			i.cfg.Name, block.Number.Int64(), hashID[:], i.cfg.LeaseDuration.Milliseconds())
		callbackCompleted = err == nil

		return err
	})
	if err == nil || !callbackCompleted {
		return err
	}

	return i.reconcileCheckpoint(ctx, block.Number.Uint64(), block.Hash(), err)
}

func (i *Indexer[T]) reconcileCheckpoint(ctx context.Context, number uint64, hash common.Hash, err error) error {
	reconcileErr := i.transact(ctx, func(_ T, q Queries) error {
		checkpoint, _, readErr := i.readCheckpoint(ctx, q)
		if readErr != nil {
			return readErr
		}

		if checkpoint == nil || checkpoint.Number != number || checkpoint.Hash != hash {
			return ErrCommitUnknown
		}

		return nil
	})
	if reconcileErr != nil {
		return errors.Join(ErrCommitUnknown, err, reconcileErr)
	}

	return nil
}

func (i *Indexer[T]) lockCheckpoint(ctx context.Context, q Queries, owner string, previous *Checkpoint) error {
	var (
		number sql.NullInt64
		hash   []byte
		valid  bool
	)

	err := q.QueryRow(ctx, `SELECT block_number, block_hash,
		COALESCE(owner=$2 AND lease_until > clock_timestamp(), false)
		FROM evmkit_indexer_checkpoints WHERE name=$1 FOR UPDATE`, i.cfg.Name, owner).Scan(&number, &hash, &valid)
	if err != nil {
		return err
	}

	if !valid || previous == nil && number.Valid ||
		previous != nil && (!number.Valid || uint64(number.Int64) != previous.Number || !bytes.Equal(hash, previous.Hash[:])) {
		return ErrLeadership
	}

	return nil
}

func (i *Indexer[T]) recordBlock(ctx context.Context, q Queries, block *types.Header, logs []types.Log) error {
	data, err := json.Marshal(logs)
	if err != nil {
		return err
	}

	hash := block.Hash()

	number := block.Number.Int64()
	if err := q.Exec(ctx, `INSERT INTO evmkit_indexer_blocks
		(name, block_number, block_hash, parent_hash, logs) VALUES ($1,$2,$3,$4,$5)`,
		i.cfg.Name, number, hash[:], block.ParentHash[:], data); err != nil {
		return err
	}

	if i.cfg.CacheLogs || uint64(number) < i.cfg.Finality.depth {
		return nil
	}

	return q.Exec(ctx, `DELETE FROM evmkit_indexer_blocks WHERE name=$1 AND block_number <= $2`,
		i.cfg.Name, number-int64(i.cfg.Finality.depth))
}

func (i *Indexer[T]) validateReplay(ctx context.Context, genesis common.Hash, fingerprint [32]byte) error {
	return i.transact(ctx, func(_ T, q Queries) error {
		var matches bool

		err := q.QueryRow(ctx, `SELECT schema_version = 1 AND chain_id=$2 AND genesis=$3 AND sources=$4
			FROM evmkit_indexer_checkpoints WHERE name=$1`, i.cfg.ReplayFrom, strconv.FormatUint(i.client.ChainID(), 10),
			genesis[:], fingerprint[:]).Scan(&matches)
		if err != nil || !matches {
			return fmt.Errorf("indexer: replay origin %q: %w", i.cfg.ReplayFrom, errors.Join(ErrIncompatible, err))
		}

		return nil
	})
}

func (i *Indexer[T]) recordFailure(ctx context.Context, owner string, cause error) error {
	failure := Failure{
		Category: "processing",
		At:       time.Now().UTC(),
	}

	var handler *ProcessingError
	switch {
	case errors.As(cause, &handler):
		failure.Category = "handler"
		if errors.Is(cause, ErrDecode) {
			failure.Category = "decode"
		}

		failure.Block = &handler.Log.BlockNumber
		failure.BlockHash = handler.Log.BlockHash
		failure.Transaction = handler.Log.TxHash
		failure.Address = handler.Log.Address
		failure.LogIndex = handler.Log.Index
		failure.Event = handler.Signature
		failure.Handler = handler.Handler
	case errors.Is(cause, ErrCanonical), errors.Is(cause, ErrRetention):
		failure.Category = "canonical"
	case errors.Is(cause, ErrFinality):
		failure.Category = "finality"
	case errors.Is(cause, ErrCommitUnknown):
		failure.Category = "commit_unknown"
	}

	data, err := json.Marshal(failure)
	if err != nil {
		return err
	}

	return i.transact(ctx, func(_ T, q Queries) error {
		return q.Exec(ctx, `UPDATE evmkit_indexer_checkpoints SET last_failure=$3
			WHERE name=$1 AND owner=$2 AND lease_until > clock_timestamp()`, i.cfg.Name, owner, data)
	})
}
