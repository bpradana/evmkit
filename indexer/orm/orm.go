// Package orm adapts Bun, GORM and pgx transactions to evmkit indexers.
package orm

import (
	"context"
	"database/sql"
	"errors"

	"github.com/bpradana/evmkit/indexer"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/uptrace/bun"
	"gorm.io/gorm"
)

type adapter[T any] func(context.Context, func(T, indexer.Queries) error) error

func (a adapter[T]) Transact(ctx context.Context, apply func(T, indexer.Queries) error) error {
	return a(ctx, apply)
}

// Bun adapts an application-owned PostgreSQL or MySQL Bun pool.
func Bun(db *bun.DB) indexer.Adapter[bun.Tx] {
	return adapter[bun.Tx](func(ctx context.Context, apply func(bun.Tx, indexer.Queries) error) error {
		if db == nil {
			return errors.New("indexer: Bun database required")
		}

		return db.RunInTx(ctx, &sql.TxOptions{
			Isolation: sql.LevelReadCommitted,
		}, func(_ context.Context, tx bun.Tx) error {
			return apply(tx, sqlQueries{
				conn: tx.Tx,
			})
		})
	})
}

// GORM adapts an application-owned PostgreSQL or MySQL GORM database.
func GORM(db *gorm.DB) indexer.Adapter[*gorm.DB] {
	return adapter[*gorm.DB](func(ctx context.Context, apply func(*gorm.DB, indexer.Queries) error) error {
		if db == nil {
			return errors.New("indexer: GORM database required")
		}

		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return apply(tx, sqlQueries{
				conn: tx.Statement.ConnPool,
			})
		}, &sql.TxOptions{
			Isolation: sql.LevelReadCommitted,
		})
	})
}

// PGX adapts an application-owned pgx PostgreSQL pool.
func PGX(db *pgxpool.Pool) indexer.Adapter[pgx.Tx] {
	return adapter[pgx.Tx](func(ctx context.Context, apply func(pgx.Tx, indexer.Queries) error) error {
		if db == nil {
			return errors.New("indexer: pgx pool required")
		}

		return pgx.BeginTxFunc(ctx, db, pgx.TxOptions{
			IsoLevel: pgx.ReadCommitted,
		}, func(tx pgx.Tx) error {
			return apply(tx, pgxQueries{
				tx: tx,
			})
		})
	})
}

type sqlQueries struct {
	conn interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
		QueryRowContext(context.Context, string, ...any) *sql.Row
	}
}

func (q sqlQueries) Exec(ctx context.Context, stmt string, args ...any) error {
	_, err := q.conn.ExecContext(ctx, stmt, args...)

	return err
}

func (q sqlQueries) QueryRow(ctx context.Context, stmt string, args ...any) indexer.Row {
	return q.conn.QueryRowContext(ctx, stmt, args...)
}

type pgxQueries struct {
	tx pgx.Tx
}

func (q pgxQueries) Exec(ctx context.Context, stmt string, args ...any) error {
	_, err := q.tx.Exec(ctx, stmt, args...)

	return err
}

func (q pgxQueries) QueryRow(ctx context.Context, stmt string, args ...any) indexer.Row {
	return pgxRow{
		Row: q.tx.QueryRow(ctx, stmt, args...),
	}
}

type pgxRow struct {
	pgx.Row
}

func (r pgxRow) Scan(dest ...any) error {
	err := r.Row.Scan(dest...)
	if errors.Is(err, pgx.ErrNoRows) {
		return sql.ErrNoRows
	}

	return err
}
