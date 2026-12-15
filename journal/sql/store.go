package sqljournal

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strconv"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
)

var _ evmkit.Store = (*SQLStore)(nil)

// NewPostgreSQL configures a chain-scoped atomic store using an application-owned
// database pool. Call Migrate before passing the store to evmkit.WithStore.
func NewPostgreSQL(db *sql.DB, chainID uint64) *SQLStore {
	return New(db, PostgreSQL, chainID)
}

// ChainID identifies the network this store coordinates.
func (s *SQLStore) ChainID() uint64 {
	return s.chain
}

type accountTx struct {
	store *SQLStore
	tx    *sql.Tx
	from  common.Address
}

func (a accountTx) ByKey(ctx context.Context, key string) (evmkit.Entry, bool, error) {
	return a.store.ByKeyInTx(ctx, a.tx, a.from, key)
}

func (a accountTx) ByNonce(ctx context.Context, nonce uint64) ([]evmkit.Entry, error) {
	return a.store.entries(ctx, a.tx, a.from, "nonce_value=?", strconv.FormatUint(nonce, 10))
}

func (a accountTx) NextNonce(ctx context.Context) (uint64, error) {
	// Canonical unsigned decimal strings sort numerically by length, then text.
	query := a.store.query(`SELECT nonce_value FROM evmkit_entries WHERE chain_id=? AND sender=?
		ORDER BY LENGTH(nonce_value) DESC, nonce_value DESC LIMIT 1`)

	var value string

	err := a.tx.QueryRowContext(ctx, query, strconv.FormatUint(a.store.chain, 10), a.from.Hex()).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}

	if err != nil {
		return 0, err
	}

	nonce, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, err
	}

	if nonce == math.MaxUint64 {
		return nonce, nil
	}

	return nonce + 1, nil
}

// Update locks the chain and sender until the prepared attempt commits.
// PostgreSQL serializes writers for that sender. SQLite takes a database write
// lock. The signer must never broadcast or reenter the store from prepare.
func (s *SQLStore) Update(ctx context.Context, from common.Address, prepare func(evmkit.AccountStore) (evmkit.Entry, error)) (evmkit.Entry, error) {
	if s.db == nil || s.chain == 0 || s.dialect != PostgreSQL && s.dialect != SQLite {
		return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, errors.New("atomic SQL store requires PostgreSQL or SQLite, a chain and a database"))
	}

	var opts *sql.TxOptions
	if s.dialect == PostgreSQL {
		opts = &sql.TxOptions{
			Isolation: sql.LevelReadCommitted,
		}
	}

	tx, err := s.db.BeginTx(ctx, opts)
	if err != nil {
		return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, err)
	}
	defer func() {
		// Commit or cancellation may have already ended the transaction.
		// Rollback on a preparation failure releases the database lock.
		_ = tx.Rollback()
	}()

	if s.dialect == PostgreSQL {
		if _, err := tx.ExecContext(ctx, "SET LOCAL synchronous_commit = on"); err != nil {
			return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, err)
		}
	}

	chain, sender := strconv.FormatUint(s.chain, 10), from.Hex()

	_, err = tx.ExecContext(ctx, s.query(`INSERT INTO evmkit_senders(chain_id,sender)
		VALUES(?,?) ON CONFLICT(chain_id,sender) DO NOTHING`), chain, sender)
	if err != nil {
		return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, err)
	}

	if s.dialect == PostgreSQL {
		var locked string

		err = tx.QueryRowContext(ctx, s.query(`SELECT sender FROM evmkit_senders
			WHERE chain_id=? AND sender=? FOR UPDATE`), chain, sender).Scan(&locked)
		if err != nil {
			return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, err)
		}
	}

	entry, err := prepare(accountTx{
		store: s,
		tx:    tx,
		from:  from,
	})
	if err != nil || entry.Hash == (common.Hash{}) {
		return evmkit.Entry{}, err
	}

	if entry.ChainID != s.chain || entry.From != from {
		return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, evmkit.ErrWrongChain)
	}

	if err := s.PutInTx(ctx, tx, entry); err != nil {
		return evmkit.Entry{}, errors.Join(evmkit.ErrJournal, err)
	}

	if err := ctx.Err(); err != nil {
		return evmkit.Entry{}, err
	}

	if err := tx.Commit(); err != nil {
		return entry, errors.Join(evmkit.ErrJournal, &evmkit.CommitError{
			ChainID: entry.ChainID,
			Sender:  from,
			Key:     entry.Key,
			Hash:    entry.Hash,
			Nonce:   entry.Nonce,
			Cause:   err,
		})
	}

	return entry, nil
}
