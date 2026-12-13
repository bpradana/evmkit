//go:build cgo

package journal_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/journal"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
	_ "github.com/mattn/go-sqlite3"
)

func openSQLite(t *testing.T) (*sql.DB, *journal.SQLStore) {
	t.Helper()

	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}

	db.SetMaxOpenConns(1)
	t.Cleanup(func() {
		_ = db.Close()
	})

	store := journal.SQL(db, journal.SQLite, 1337)
	if err = store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}

	return db, store
}

func TestSQLiteAtomicPrepareAndCommit(t *testing.T) {
	db, store := openSQLite(t)
	c := evmtest.New(t, evmkit.WithJournal(store))
	a, b := c.Account("alice"), c.Account("bob")
	w := c.Client().WithSigner(a)
	ctx := t.Context()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tx.Rollback()
	}()

	signed, err := w.Prepare(ctx, evmkit.Tx{
		To:    b.Address(),
		Value: units.Ether("1"),
	}, evmkit.Key("once"), evmkit.InTx(tx))
	if err != nil {
		t.Fatal(err)
	}

	if err = w.SendRaw(ctx, signed).Err(); !errors.Is(err, evmkit.ErrJournal) {
		t.Fatalf("uncommitted send: %v", err)
	}

	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}

	p := w.SendRaw(ctx, signed)
	if err = p.Err(); err != nil {
		t.Fatal(err)
	}

	c.Mine(1)

	if _, err = p.Wait(ctx); err != nil {
		t.Fatal(err)
	}

	replayed, err := w.Pending(ctx, "once")
	if err != nil {
		t.Fatal(err)
	}

	hash, err := replayed.Hash()
	if err != nil || hash != signed.Hash() {
		t.Fatalf("loaded = %s, %v", hash, err)
	}

	evmtest.AssertBalance(t, c, b.Address(), units.Ether("10001"))
}

func TestSQLiteJournalConflictsAndRollback(t *testing.T) {
	db, store := openSQLite(t)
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

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		_ = tx.Rollback()
	}()

	if err = store.PutInTx(ctx, tx, entry); err != nil {
		t.Fatal(err)
	}

	if e, ok, err := store.ByKeyInTx(ctx, tx, addr, "test"); err != nil || !ok || e.Hash != entry.Hash {
		t.Fatalf("within transaction = %+v, %t, %v", e, ok, err)
	}

	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := store.ByKey(ctx, addr, "test"); ok || err != nil {
		t.Fatalf("rolled back entry exists: %t, %v", ok, err)
	}

	if err = store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}

	other := entry

	other.Nonce, other.Hash = 2, common.HexToHash("0x2")
	if err = store.Put(ctx, other); !errors.Is(err, evmkit.ErrKeyReused) {
		t.Fatalf("conflicting key error = %v", err)
	}

	entry.State = evmkit.EntryFinal
	if err = store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}

	if open, err := store.Open(ctx, addr); len(open) != 0 || err != nil {
		t.Fatalf("final entry still open: %+v, %v", open, err)
	}

	if history, err := store.ByNonce(ctx, addr, 1); err != nil || len(history) != 1 || history[0].State != evmkit.EntryFinal {
		t.Fatalf("final history = %+v, %v", history, err)
	}
}
