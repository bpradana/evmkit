//go:build cgo

package sqljournal_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/journal/sql"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
	_ "github.com/mattn/go-sqlite3"
)

func openSQLite(t *testing.T) (*sql.DB, *sqljournal.SQLStore) {
	t.Helper()

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}

	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		_ = db.Close()
	})

	store := sqljournal.New(db, sqljournal.SQLite, 1337)
	if err = store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}

	return db, store
}

func TestSQLiteJournalConflicts(t *testing.T) {
	_, store := openSQLite(t)
	ctx := t.Context()
	addr := common.HexToAddress("0xa")
	entry := evmkit.Entry{
		ChainID: 1337,
		From:    addr,
		Key:     "test",
		Nonce:   1,
		Hash:    common.HexToHash("0x1"),
		Signed:  []byte{1},
		State:   evmkit.EntryPrepared,
	}

	if err := store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}

	other := entry

	other.Nonce, other.Hash = 2, common.HexToHash("0x2")
	if err := store.Put(ctx, other); !errors.Is(err, evmkit.ErrKeyReused) {
		t.Fatalf("conflicting key error = %v", err)
	}

	entry.State = evmkit.EntryFinal
	if err := store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}

	if open, err := store.Open(ctx, addr); len(open) != 0 || err != nil {
		t.Fatalf("final entry still open: %+v, %v", open, err)
	}

	if history, err := store.ByNonce(ctx, addr, 1); err != nil || len(history) != 1 || history[0].State != evmkit.EntryFinal {
		t.Fatalf("final history = %+v, %v", history, err)
	}
}

func TestSQLiteRolledBackPrepareDoesNotConsumeNonce(t *testing.T) {
	db, store := openSQLite(t)
	chain := evmtest.New(t, evmkit.WithStore(store))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := chain.Client().WithSigner(alice)
	ctx := t.Context()

	if _, err := db.ExecContext(ctx, "CREATE TRIGGER reject_attempt BEFORE INSERT ON evmkit_entries BEGIN SELECT RAISE(ABORT, 'test write failure'); END"); err != nil {
		t.Fatal(err)
	}

	payment := evmkit.Tx{
		To: bob.Address(),
	}

	if pending, err := wallet.Send(ctx, payment, evmkit.Key("rollback")); pending != nil || !errors.Is(err, evmkit.ErrJournal) {
		t.Fatalf("failed write = %v, %v", pending, err)
	}

	if nonce, err := chain.Client().Nonce(ctx, alice.Address()); nonce != 0 || err != nil {
		t.Fatalf("unexpected broadcast, nonce = %d, %v", nonce, err)
	}

	if _, err := db.ExecContext(ctx, "DROP TRIGGER reject_attempt"); err != nil {
		t.Fatal(err)
	}

	signed, err := wallet.Prepare(ctx, payment, evmkit.Key("rollback"))
	if err != nil || signed.Nonce() != 0 {
		t.Fatalf("prepared after rollback = %v, %v", signed, err)
	}
}

func TestSQLiteMigrationAddsNonceIndex(t *testing.T) {
	db, store := openSQLite(t)

	if _, err := db.ExecContext(t.Context(), "DROP INDEX evmkit_entries_nonce"); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := store.Migrate(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := db.QueryContext(t.Context(), "SELECT name FROM pragma_index_info('evmkit_entries_nonce') ORDER BY seqno")
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = rows.Close()
	}()

	for _, want := range []string{"chain_id", "sender", "nonce_value"} {
		var got string

		if !rows.Next() {
			t.Fatalf("missing indexed column %s", want)
		}

		if err = rows.Scan(&got); err != nil || got != want {
			t.Fatalf("indexed column = %q, %v; want %q", got, err, want)
		}
	}

	if rows.Next() || rows.Err() != nil {
		t.Fatalf("unexpected index results: %v", rows.Err())
	}
}

func TestSQLiteStoreReopensPreparedAttempt(t *testing.T) {
	db, store := openSQLite(t)
	chain := evmtest.New(t, evmkit.WithStore(store))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	ctx := t.Context()
	payment := evmkit.Tx{
		To:    bob.Address(),
		Value: units.Ether("1"),
	}

	first, err := chain.Client().WithSigner(alice).Prepare(ctx, payment, evmkit.Key("sqlite-prepared"))
	if err != nil {
		t.Fatal(err)
	}

	reopened := sqljournal.New(db, sqljournal.SQLite, chain.Client().ChainID())

	client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithStore(reopened))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	wallet := client.WithSigner(alice)

	pending, err := wallet.Send(ctx, payment, evmkit.Key("sqlite-prepared"))
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(ctx)
	if err != nil || receipt.TxHash != first.Hash() {
		t.Fatalf("recovered receipt = %v, %v", receipt, err)
	}
}

func TestSQLiteJournalSchemaVersion(t *testing.T) {
	db, store := openSQLite(t)
	ctx := t.Context()

	version, err := store.SchemaVersion(ctx)
	if err != nil || version != 1 {
		t.Fatalf("schema version = %d, %v", version, err)
	}

	if _, err := db.ExecContext(ctx, "DROP INDEX evmkit_entries_nonce"); err != nil {
		t.Fatal(err)
	}

	version, err = store.SchemaVersion(ctx)
	if err == nil || version != 0 {
		t.Fatalf("incomplete schema version = %d, %v", version, err)
	}
}
