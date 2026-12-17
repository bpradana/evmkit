// Package sqljournal provides SQL storage for evmkit signed transactions.
package sqljournal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
)

// Dialect identifies an SQL database's placeholder and conflict syntax.
type Dialect string

const (
	// PostgreSQL uses numbered statement parameters.
	PostgreSQL Dialect = "postgres"
	// SQLite uses question mark statement parameters.
	SQLite Dialect = "sqlite"
	// MySQL uses question mark statement parameters and duplicate-key clauses.
	MySQL Dialect = "mysql"
)

// SQLStore implements a chain-scoped durable journal over database/sql.
type SQLStore struct {
	db      *sql.DB
	dialect Dialect
	chain   uint64
}

// New configures a chain-scoped transaction store. Install the chosen database driver in the application
// and call Migrate before opening a wallet.
func New(db *sql.DB, dialect Dialect, chainID uint64) *SQLStore {
	return &SQLStore{
		db,
		dialect,
		chainID,
	}
}

// SchemaVersion checks the journal tables and indexes without migrating or
// writing data. Version 1 is the current durable journal layout.
func (s *SQLStore) SchemaVersion(ctx context.Context) (int, error) {
	if s.db == nil || s.dialect != PostgreSQL && s.dialect != SQLite && s.dialect != MySQL {
		return 0, errors.New("journal: database and supported dialect required")
	}

	for _, query := range []string{
		"SELECT chain_id,sender,tx_hash,payment_key,nonce_value,entry_state,entry_json FROM evmkit_entries WHERE 1=0",
		"SELECT chain_id,sender FROM evmkit_senders WHERE 1=0",
	} {
		rows, err := s.db.QueryContext(ctx, query)
		if err != nil {
			return 0, err
		}

		if err := rows.Close(); err != nil {
			return 0, err
		}
	}

	query := "SELECT COUNT(*) FROM pg_indexes WHERE schemaname=current_schema() AND tablename='evmkit_entries' AND indexname IN ('evmkit_entries_high_water','evmkit_entries_nonce')"

	switch s.dialect {
	case SQLite:
		query = "SELECT COUNT(*) FROM pragma_index_list('evmkit_entries') WHERE name IN ('evmkit_entries_high_water','evmkit_entries_nonce')"
	case MySQL:
		query = "SELECT COUNT(DISTINCT index_name) FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name='evmkit_entries' AND index_name IN ('evmkit_entries_high_water','evmkit_entries_nonce')"
	}

	var count int
	if err := s.db.QueryRowContext(ctx, query).Scan(&count); err != nil {
		return 0, err
	}

	if count != 2 {
		return 0, errors.New("journal: schema incomplete; run the store migration")
	}

	return 1, nil
}

// Migrate creates the store tables and indexes if needed.
func (s *SQLStore) Migrate(ctx context.Context) error {
	if s.db == nil || s.chain == 0 {
		return errors.New("journal: a database and chain ID are required")
	}

	switch s.dialect {
	case PostgreSQL, SQLite, MySQL:
	default:
		return errors.New("journal: unsupported SQL dialect")
	}

	text, engine := "TEXT", ""
	if s.dialect == MySQL {
		text, engine = "LONGTEXT", " ENGINE=InnoDB"
	}

	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS evmkit_entries (
		chain_id VARCHAR(20) NOT NULL,
		sender VARCHAR(42) NOT NULL,
		tx_hash VARCHAR(66) NOT NULL,
		payment_key VARCHAR(64),
		nonce_value VARCHAR(20) NOT NULL,
		entry_state VARCHAR(16) NOT NULL,
		entry_json `+text+` NOT NULL,
		PRIMARY KEY(chain_id,sender,tx_hash),
		UNIQUE(chain_id,sender,payment_key)
	)`+engine)
	if err != nil {
		return err
	}

	if _, err = s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS evmkit_senders (
		chain_id VARCHAR(20) NOT NULL,
		sender VARCHAR(42) NOT NULL,
		PRIMARY KEY(chain_id,sender)
	)`+engine); err != nil {
		return err
	}

	if s.dialect == MySQL {
		var count int

		err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.tables
			WHERE table_schema = DATABASE() AND table_name IN ('evmkit_entries','evmkit_senders')
			AND engine = 'InnoDB'`).Scan(&count)
		if err != nil {
			return err
		}

		if count != 2 {
			return errors.New("journal: MySQL requires InnoDB for both evmkit tables")
		}

		if err := s.mysqlIndex(ctx, "evmkit_entries_high_water",
			`CREATE INDEX evmkit_entries_high_water ON evmkit_entries (chain_id,sender,(LENGTH(nonce_value)),nonce_value)`); err != nil {
			return err
		}

		return s.mysqlIndex(ctx, "evmkit_entries_nonce",
			`CREATE INDEX evmkit_entries_nonce ON evmkit_entries (chain_id,sender,nonce_value)`)
	}

	if _, err = s.db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS evmkit_entries_high_water
		ON evmkit_entries (chain_id,sender,LENGTH(nonce_value),nonce_value)`); err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx, `CREATE INDEX IF NOT EXISTS evmkit_entries_nonce
		ON evmkit_entries (chain_id,sender,nonce_value)`)

	return err
}

func (s *SQLStore) mysqlIndex(ctx context.Context, name, statement string) error {
	const exists = `SELECT EXISTS(SELECT 1 FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'evmkit_entries' AND index_name = ?)`

	var found bool
	if err := s.db.QueryRowContext(ctx, exists, name).Scan(&found); err != nil || found {
		return err
	}

	_, err := s.db.ExecContext(ctx, statement)
	if err != nil {
		// Another migration may have created this index concurrently.
		if check := s.db.QueryRowContext(ctx, exists, name).Scan(&found); check == nil && found {
			return nil
		}
	}

	return err
}

// Put atomically records signed bytes or updates an existing entry's state.
func (s *SQLStore) Put(ctx context.Context, e evmkit.Entry) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if err = s.putInTx(ctx, tx, e); err != nil {
		return err
	}

	return tx.Commit()
}

func (s *SQLStore) putInTx(ctx context.Context, tx *sql.Tx, e evmkit.Entry) error {
	if e.ChainID != s.chain {
		return evmkit.ErrWrongChain
	}

	chain, from, hash := strconv.FormatUint(e.ChainID, 10), e.From.Hex(), e.Hash.Hex()

	var key any
	if e.Key != "" && e.Replaces == (common.Hash{}) {
		key = keyHash(e.Key)
	}

	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}

	insert := `INSERT INTO evmkit_entries(chain_id,sender,tx_hash,payment_key,nonce_value,entry_state,entry_json) VALUES(?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`
	if s.dialect == MySQL {
		insert = `INSERT INTO evmkit_entries(chain_id,sender,tx_hash,payment_key,nonce_value,entry_state,entry_json) VALUES(?,?,?,?,?,?,?) ON DUPLICATE KEY UPDATE tx_hash=tx_hash`
	}

	if _, err = tx.ExecContext(ctx, s.query(insert), chain, from, hash, key, strconv.FormatUint(e.Nonce, 10), e.State, string(raw)); err != nil {
		return err
	}

	query := `SELECT entry_json FROM evmkit_entries WHERE chain_id=? AND sender=? AND tx_hash=?`
	if s.dialect != SQLite {
		query += " FOR UPDATE"
	}

	stored, found, err := readEntry(tx.QueryRowContext(ctx, s.query(query), chain, from, hash))
	if err != nil {
		return err
	}

	if !found {
		return evmkit.ErrKeyReused
	}

	if !bytes.Equal(stored.Signed, e.Signed) || stored.Nonce != e.Nonce || stored.Replaces != e.Replaces || stored.Cancellation != e.Cancellation {
		return errors.Join(evmkit.ErrJournal, errors.New("transaction attempt identity changed"))
	}

	if stored.Key != "" && e.Key != "" && (stored.Key != e.Key || stored.Payload != e.Payload) {
		return evmkit.ErrKeyReused
	}

	if stored.State == evmkit.EntryFinal || stored.State == evmkit.EntrySuperseded ||
		stored.State == evmkit.EntryBroadcast && (e.State == evmkit.EntryPrepared || e.State == evmkit.EntryBroadcastUnknown) ||
		stored.State == evmkit.EntryBroadcastUnknown && e.State == evmkit.EntryPrepared {
		return nil
	}

	if e.Key == "" && stored.Key != "" {
		e.Key, e.Payload = stored.Key, stored.Payload
		if e.Replaces == (common.Hash{}) {
			key = keyHash(e.Key)
		}
	}

	e.CreatedAt = stored.CreatedAt

	raw, err = json.Marshal(e)
	if err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, s.query(`UPDATE evmkit_entries SET entry_state=?,entry_json=?,payment_key=? WHERE chain_id=? AND sender=? AND tx_hash=?`), e.State, string(raw), key, chain, from, hash)
	if err != nil {
		return err
	}

	return nil
}

// ByKey returns the original journaled payment.
func (s *SQLStore) ByKey(ctx context.Context, from common.Address, key string) (evmkit.Entry, bool, error) {
	return readEntry(s.db.QueryRowContext(ctx, s.query(`SELECT entry_json FROM evmkit_entries WHERE chain_id=? AND sender=? AND payment_key=?`), strconv.FormatUint(s.chain, 10), from.Hex(), keyHash(key)))
}

func (s *SQLStore) byKeyInTx(ctx context.Context, tx *sql.Tx, from common.Address, key string) (evmkit.Entry, bool, error) {
	return readEntry(tx.QueryRowContext(ctx, s.query(`SELECT entry_json FROM evmkit_entries WHERE chain_id=? AND sender=? AND payment_key=?`), strconv.FormatUint(s.chain, 10), from.Hex(), keyHash(key)))
}

// Open returns outstanding entries for the sender.
func (s *SQLStore) Open(ctx context.Context, from common.Address) ([]evmkit.Entry, error) {
	return s.entries(ctx, s.db, from, "entry_state NOT IN ('final','superseded')")
}

// ByNonce returns all stored attempts for a nonce, including finalized entries.
func (s *SQLStore) ByNonce(ctx context.Context, from common.Address, nonce uint64) ([]evmkit.Entry, error) {
	return s.entries(ctx, s.db, from, "nonce_value=?", strconv.FormatUint(nonce, 10))
}

func (s *SQLStore) entries(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, from common.Address, filter string, args ...any) ([]evmkit.Entry, error) {
	params := append([]any{strconv.FormatUint(s.chain, 10), from.Hex()}, args...)

	rows, err := db.QueryContext(ctx, s.query("SELECT entry_json FROM evmkit_entries WHERE chain_id=? AND sender=? AND "+filter), params...)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close()
	}()

	var entries []evmkit.Entry

	for rows.Next() {
		entry, _, err := readEntry(rows)
		if err != nil {
			return nil, err
		}

		entries = append(entries, entry)
	}

	return entries, rows.Err()
}

func keyHash(key string) string {
	hash := sha256.Sum256([]byte(key))
	return hex.EncodeToString(hash[:])
}

func readEntry(row interface{ Scan(...any) error }) (evmkit.Entry, bool, error) {
	var (
		e   evmkit.Entry
		raw string
	)

	err := row.Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return e, false, nil
	}

	if err != nil {
		return e, false, err
	}

	if err = json.Unmarshal([]byte(raw), &e); err != nil {
		return e, false, err
	}

	return e, true, nil
}

func (s *SQLStore) query(query string) string {
	if s.dialect != PostgreSQL {
		return query
	}

	var result strings.Builder

	n := 0

	for _, r := range query {
		if r == '?' {
			n++
			fmt.Fprintf(&result, "$%d", n)
		} else {
			result.WriteRune(r)
		}
	}

	return result.String()
}
