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

	if _, err = w.SendRaw(ctx, signed); !errors.Is(err, evmkit.ErrJournal) {
		t.Fatalf("uncommitted send: %v", err)
	}

	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}

	p, pErr := w.SendRaw(ctx, signed)
	if pErr != nil {
		t.Fatal(pErr)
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

func TestSQLiteRolledBackPrepareDoesNotConsumeNonce(t *testing.T) {
	for _, prepareAgain := range []bool{false, true} {
		name := "send"
		if prepareAgain {
			name = "prepare"
		}

		t.Run(name, func(t *testing.T) {
			db, store := openSQLite(t)
			chain := evmtest.New(t, evmkit.WithJournal(store))
			alice, bob := chain.Account("alice"), chain.Account("bob")
			w := chain.Client().WithSigner(alice)
			ctx := t.Context()

			dbTx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}

			defer func() {
				_ = dbTx.Rollback()
			}()

			payment := evmkit.Tx{
				To:    bob.Address(),
				Value: units.Ether("1"),
			}

			rolledBack, err := w.Prepare(ctx, payment, evmkit.Key("rolled-back"), evmkit.InTx(dbTx))
			if err != nil {
				t.Fatal(err)
			}

			if err = dbTx.Rollback(); err != nil {
				t.Fatal(err)
			}

			var (
				next    *evmkit.Pending
				sendErr error
			)

			if prepareAgain {
				signed, err := w.Prepare(ctx, payment, evmkit.Key("new-payment"))
				if err != nil {
					t.Fatal(err)
				}

				next, sendErr = w.SendRaw(ctx, signed)
			} else {
				next, sendErr = w.Send(ctx, payment, evmkit.Key("new-payment"))
			}

			if sendErr != nil || next.Nonce() != rolledBack.Nonce() {
				t.Fatalf("attempt after rollback = %v, %v; want nonce %d", next, sendErr, rolledBack.Nonce())
			}

			open, err := store.Open(ctx, alice.Address())
			if err != nil || len(open) != 1 || open[0].Key != "new-payment" {
				t.Fatalf("open entries = %+v, %v", open, err)
			}

			chain.Mine(1)

			if _, err := next.Wait(ctx); err != nil {
				t.Fatal(err)
			}

			evmtest.AssertBalance(t, chain, bob.Address(), units.Ether("10001"))
		})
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
