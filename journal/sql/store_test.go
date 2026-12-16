package sqljournal_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/journal/sql"
	"github.com/ethereum/go-ethereum/common"
	"github.com/go-sql-driver/mysql"
	"github.com/lib/pq"
)

func isolatedPostgreSQL(t testing.TB) string {
	t.Helper()

	dsn := os.Getenv("EVM_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("set EVM_TEST_POSTGRES for PostgreSQL integration tests")
	}

	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := admin.Close(); err != nil {
			t.Error(err)
		}
	})

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}

	schema := fmt.Sprintf("evmkit_%x", suffix)
	if _, err := admin.ExecContext(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})

	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}

		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()

		return u.String()
	}

	return dsn + " search_path=" + schema
}

func pgStore(t testing.TB, dsn string) (*sql.DB, *sqljournal.SQLStore) {
	t.Helper()

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})

	return db, sqljournal.NewPostgreSQL(db, 1337)
}

func isolatedMySQL(t testing.TB) string {
	t.Helper()

	dsn := os.Getenv("EVM_TEST_MYSQL")
	if dsn == "" {
		t.Skip("set EVM_TEST_MYSQL for MySQL integration tests")
	}

	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}

	admin, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := admin.Close(); err != nil {
			t.Error(err)
		}
	})

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}

	schema := fmt.Sprintf("evmkit_%x", suffix)
	if _, err := admin.ExecContext(t.Context(), "CREATE DATABASE "+schema); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if _, err := admin.ExecContext(ctx, "DROP DATABASE "+schema); err != nil {
			t.Error(err)
		}
	})

	config.DBName = schema

	return config.FormatDSN()
}

func mysqlStore(t testing.TB, dsn string) (*sql.DB, *sqljournal.SQLStore) {
	t.Helper()

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})

	return db, sqljournal.NewMySQL(db, 1337)
}

func TestSQLPrepareWorker(t *testing.T) {
	name := os.Getenv("EVM_TEST_SQL_WORKER")
	if name == "" {
		t.Skip("worker runs in the multi-process integration test")
	}

	open := pgStore
	if os.Getenv("EVM_TEST_SQL_WORKER_DRIVER") == "mysql" {
		open = mysqlStore
	}

	_, store := open(t, os.Getenv("EVM_TEST_SQL_WORKER_DSN"))
	chain := evmtest.New(t, evmkit.WithStore(store))
	wallet := chain.Client().WithSigner(chain.Account("alice"))

	tx := evmkit.Tx{
		To:    chain.Account("bob").Address(),
		Value: big.NewInt(1),
	}
	for _, key := range []string{"shared", name + "-1", name + "-2"} {
		if _, err := wallet.Prepare(t.Context(), tx, evmkit.Key(key)); err != nil {
			t.Fatalf("prepare %s: %v", key, err)
		}
	}
}

func TestPostgreSQLMultiProcessPreparation(t *testing.T) {
	dsn := isolatedPostgreSQL(t)
	db, store := pgStore(t, dsn)

	testMultiProcessPreparation(t, "postgres", dsn, db, store)
}

func TestMySQLMultiProcessPreparation(t *testing.T) {
	dsn := isolatedMySQL(t)
	db, store := mysqlStore(t, dsn)

	testMultiProcessPreparation(t, "mysql", dsn, db, store)
}

func testMultiProcessPreparation(t *testing.T, driverName, dsn string, db *sql.DB, store *sqljournal.SQLStore) {
	t.Helper()

	if err := store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()

	names := []string{"one", "two", "three"}

	results := make(chan error, len(names))
	for _, name := range names {
		go func() {
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSQLPrepareWorker$")

			cmd.Env = append(os.Environ(), "EVM_TEST_SQL_WORKER="+name, "EVM_TEST_SQL_WORKER_DSN="+dsn, "EVM_TEST_SQL_WORKER_DRIVER="+driverName)

			output, err := cmd.CombinedOutput()
			if err != nil {
				err = fmt.Errorf("worker %s: %w\n%s", name, err, output)
			}

			results <- err
		}()
	}

	for range names {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}

	if t.Failed() {
		t.FailNow()
	}

	chain := evmtest.New(t, evmkit.WithStore(store))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	payment := evmkit.Tx{
		To:    bob.Address(),
		Value: big.NewInt(1),
	}
	wallet := chain.Client().WithSigner(alice)

	entries, err := store.Open(ctx, alice.Address())
	if err != nil || len(entries) != 7 {
		t.Fatalf("prepared attempts = %d, %v", len(entries), err)
	}

	byNonce := make(map[uint64]evmkit.Entry)
	for _, e := range entries {
		byNonce[e.Nonce] = e
	}

	for nonce := range uint64(7) {
		e, found := byNonce[nonce]
		if !found {
			t.Fatalf("missing nonce %d", nonce)
		}

		pending, err := wallet.Send(ctx, payment, evmkit.Key(e.Key))
		if err != nil {
			t.Fatal(err)
		}

		if hash, _ := pending.Hash(); hash != e.Hash {
			t.Fatalf("recovered hash = %s, want %s", hash, e.Hash)
		}
	}

	chain.Mine(1)
	balance, err := chain.Client().Balance(ctx, bob.Address())

	want := new(big.Int).Add(new(big.Int).Exp(big.NewInt(10), big.NewInt(22), nil), big.NewInt(7))
	if err != nil || balance.Cmp(want) != 0 {
		t.Fatalf("recipient balance = %v, %v, want %v", balance, err, want)
	}

	if err := chain.Close(); err != nil {
		t.Fatal(err)
	}

	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("client closed caller's database: %v", err)
	}
}

type interruptedCommitConnector struct {
	driver.Connector
	fail atomic.Bool
}

func (c *interruptedCommitConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}

	return interruptedCommitConn{
		Conn: conn,
		fail: &c.fail,
	}, nil
}

type interruptedCommitConn struct {
	driver.Conn
	fail *atomic.Bool
}

func (c interruptedCommitConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}

	return interruptedCommitTx{
		Tx:   tx,
		fail: c.fail,
	}, nil
}

type interruptedCommitTx struct {
	driver.Tx
	fail *atomic.Bool
}

func (tx interruptedCommitTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}

	if tx.fail.Swap(false) {
		return errors.New("commit acknowledgment lost")
	}

	return nil
}

func TestPostgreSQLCommitUnknownRecoversWithoutBroadcast(t *testing.T) {
	dsn := isolatedPostgreSQL(t)

	underlying, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatal(err)
	}

	testCommitUnknownRecovery(t, underlying, sqljournal.NewPostgreSQL, func() *sqljournal.SQLStore {
		_, store := pgStore(t, dsn)
		return store
	})
}

func TestMySQLCommitUnknownRecoversWithoutBroadcast(t *testing.T) {
	dsn := isolatedMySQL(t)

	config, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}

	underlying, err := mysql.NewConnector(config)
	if err != nil {
		t.Fatal(err)
	}

	testCommitUnknownRecovery(t, underlying, sqljournal.NewMySQL, func() *sqljournal.SQLStore {
		_, store := mysqlStore(t, dsn)
		return store
	})
}

func testCommitUnknownRecovery(t *testing.T, underlying driver.Connector, newStore func(*sql.DB, uint64) *sqljournal.SQLStore, reopen func() *sqljournal.SQLStore) {
	t.Helper()

	connector := &interruptedCommitConnector{
		Connector: underlying,
	}
	db := sql.OpenDB(connector)

	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})

	store := newStore(db, 1337)

	ctx := t.Context()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	chain := evmtest.New(t, evmkit.WithStore(store))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := chain.Client().WithSigner(alice)
	payment := evmkit.Tx{
		To:    bob.Address(),
		Value: big.NewInt(1),
	}

	connector.fail.Store(true)

	pending, err := wallet.Send(ctx, payment, evmkit.Key("interrupted"))

	var commit *evmkit.CommitError
	if pending == nil || !errors.As(err, &commit) || !errors.Is(err, evmkit.ErrCommitUnknown) {
		t.Fatalf("uncertain commit = %v, %v", pending, err)
	}

	if nonce, err := chain.Client().Nonce(ctx, alice.Address()); err != nil || nonce != 0 {
		t.Fatalf("unexpected broadcast, pending nonce = %d, %v", nonce, err)
	}

	reopened := reopen()

	client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithStore(reopened))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	recovery := client.WithSigner(alice)

	existing, err := recovery.PendingByHash(ctx, commit.Nonce, commit.Hash)
	if err != nil {
		t.Fatal(err)
	}

	if hash, _ := existing.Hash(); hash != commit.Hash {
		t.Fatalf("recovered hash = %s, want %s", hash, commit.Hash)
	}

	pending, err = recovery.Send(ctx, payment, evmkit.Key("interrupted"))
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(ctx)
	if err != nil || receipt.TxHash != commit.Hash {
		t.Fatalf("settled commit = %v, %v", receipt, err)
	}
}

func BenchmarkPostgreSQLPrepare(b *testing.B) {
	_, store := pgStore(b, isolatedPostgreSQL(b))

	benchmarkSQLPrepare(b, store)
}

func BenchmarkMySQLPrepare(b *testing.B) {
	_, store := mysqlStore(b, isolatedMySQL(b))

	benchmarkSQLPrepare(b, store)
}

func benchmarkSQLPrepare(b *testing.B, store *sqljournal.SQLStore) {
	b.Helper()

	if err := store.Migrate(b.Context()); err != nil {
		b.Fatal(err)
	}

	chain := evmtest.New(b, evmkit.WithStore(store))
	wallet := chain.Client().WithSigner(chain.Account("alice"))
	tx := evmkit.Tx{
		To:       chain.Account("bob").Address(),
		Gas:      21_000,
		GasPrice: big.NewInt(2_000_000_000),
	}

	b.ReportAllocs()
	b.ResetTimer()

	for range b.N {
		if _, err := wallet.Prepare(b.Context(), tx, evmkit.NoSimulate()); err != nil {
			b.Fatal(err)
		}
	}
}

// timedStore measures from Update entry to callback start, then from callback
// start to Update return. The first interval includes transaction setup and
// lock acquisition. The second includes preparation and commit.
type timedStore struct {
	evmkit.Store
	wait []time.Duration
	hold []time.Duration
}

func (s *timedStore) Update(ctx context.Context, from common.Address, prepare func(evmkit.AccountStore) (evmkit.Entry, error)) (evmkit.Entry, error) {
	started := time.Now()

	var acquired time.Time

	entry, err := s.Store.Update(ctx, from, func(account evmkit.AccountStore) (evmkit.Entry, error) {
		acquired = time.Now()
		return prepare(account)
	})
	if err == nil && !acquired.IsZero() {
		s.wait = append(s.wait, acquired.Sub(started))
		s.hold = append(s.hold, time.Since(acquired))
	}

	return entry, err
}

func BenchmarkSQLSenderContention(b *testing.B) {
	for _, backend := range []struct {
		name    string
		isolate func(testing.TB) string
		store   func(testing.TB, string) (*sql.DB, *sqljournal.SQLStore)
	}{
		{
			name:    "PostgreSQL",
			isolate: isolatedPostgreSQL,
			store:   pgStore,
		},
		{
			name:    "MySQL",
			isolate: isolatedMySQL,
			store:   mysqlStore,
		},
	} {
		b.Run(backend.name, func(b *testing.B) {
			for _, scenario := range []struct {
				name   string
				method string
				delay  time.Duration
			}{
				{
					name: "baseline",
				},
				{
					name:   "nonce-50ms",
					method: "eth_getTransactionCount",
					delay:  50 * time.Millisecond,
				},
				{
					name:   "balance-10ms",
					method: "eth_getBalance",
					delay:  10 * time.Millisecond,
				},
				{
					name:   "balance-50ms",
					method: "eth_getBalance",
					delay:  50 * time.Millisecond,
				},
			} {
				b.Run(scenario.name, func(b *testing.B) {
					benchmarkSenderContention(b, backend.isolate(b), backend.store, scenario.method, scenario.delay)
				})
			}
		})
	}
}

func benchmarkSenderContention(b *testing.B, dsn string, open func(testing.TB, string) (*sql.DB, *sqljournal.SQLStore), method string, delay time.Duration) {
	b.Helper()

	chain := evmtest.New(b)
	signer := chain.Account("alice")
	tx := evmkit.Tx{
		To:       chain.Account("bob").Address(),
		Gas:      21_000,
		GasPrice: big.NewInt(2_000_000_000),
	}

	var delayed atomic.Int64

	delayRPC := func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			if req.Method == method {
				delayed.Add(1)

				timer := time.NewTimer(delay)
				defer timer.Stop()

				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-timer.C:
				}
			}

			return next(ctx, req)
		}
	}

	var wallets [2]*evmkit.Wallet

	var stores [2]*timedStore

	for i := range wallets {
		_, sqlStore := open(b, dsn)
		if i == 0 {
			if err := sqlStore.Migrate(b.Context()); err != nil {
				b.Fatal(err)
			}
		}

		store := &timedStore{
			Store: sqlStore,
			wait:  make([]time.Duration, 0, (b.N+1)/2),
			hold:  make([]time.Duration, 0, (b.N+1)/2),
		}

		client, err := evmkit.Dial(b.Context(), chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithStore(store), evmkit.WithMiddleware(delayRPC))
		if err != nil {
			b.Fatal(err)
		}

		b.Cleanup(func() {
			if err := client.Close(); err != nil {
				b.Error(err)
			}
		})

		wallets[i], stores[i] = client.WithSigner(signer), store
	}

	ctx := b.Context()
	results := make([]uint64, b.N)
	failures := make(chan error, len(wallets))

	b.ResetTimer()

	var workers sync.WaitGroup
	for i, wallet := range wallets {
		workers.Go(func() {
			for attempt := i; attempt < b.N; attempt += len(wallets) {
				signed, err := wallet.Prepare(ctx, tx, evmkit.NoSimulate())
				if err != nil {
					failures <- err
					return
				}

				results[attempt] = signed.Nonce()
			}
		})
	}

	workers.Wait()
	b.StopTimer()
	close(failures)

	for err := range failures {
		b.Fatal(err)
	}

	slices.Sort(results)

	for i, nonce := range results {
		if nonce != uint64(i) {
			b.Fatalf("nonce %d = %d", i, nonce)
		}
	}

	if method != "" && delayed.Load() != int64(b.N) {
		b.Fatalf("delayed %s calls = %d, want %d", method, delayed.Load(), b.N)
	}

	wait := append(stores[0].wait, stores[1].wait...)

	hold := append(stores[0].hold, stores[1].hold...)
	if len(wait) != b.N || len(hold) != b.N {
		b.Fatalf("recorded %d waits and %d holds for %d attempts", len(wait), len(hold), b.N)
	}

	for _, measurement := range []struct {
		name    string
		samples []time.Duration
	}{
		{
			name:    "acquire",
			samples: wait,
		},
		{
			name:    "hold",
			samples: hold,
		},
	} {
		slices.Sort(measurement.samples)
		b.ReportMetric(float64(measurement.samples[(b.N-1)/2])/float64(time.Millisecond), measurement.name+"-p50-ms")
		b.ReportMetric(float64(measurement.samples[(95*b.N+99)/100-1])/float64(time.Millisecond), measurement.name+"-p95-ms")
	}

	b.ReportMetric(float64(b.N)/b.Elapsed().Seconds(), "attempts/s")
}

func TestPostgreSQLStorageFailureRollsBackNonce(t *testing.T) {
	dsn := isolatedPostgreSQL(t)
	db, store := pgStore(t, dsn)

	testStorageFailureRollsBackNonce(t, db, store, "DROP CONSTRAINT")
}

func TestMySQLStorageFailureRollsBackNonce(t *testing.T) {
	db, store := mysqlStore(t, isolatedMySQL(t))

	testStorageFailureRollsBackNonce(t, db, store, "DROP CHECK")
}

func testStorageFailureRollsBackNonce(t *testing.T, db *sql.DB, store *sqljournal.SQLStore, dropCheck string) {
	t.Helper()

	ctx := t.Context()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx, "ALTER TABLE evmkit_entries ADD CONSTRAINT reject_test_attempt CHECK (false)"); err != nil {
		t.Fatal(err)
	}

	chain := evmtest.New(t, evmkit.WithStore(store))
	alice, bob := chain.Account("alice"), chain.Account("bob")
	wallet := chain.Client().WithSigner(alice)

	payment := evmkit.Tx{
		To: bob.Address(),
	}
	if pending, err := wallet.Send(ctx, payment, evmkit.Key("write-failure")); pending != nil || !errors.Is(err, evmkit.ErrJournal) {
		t.Fatalf("failed write = %v, %v", pending, err)
	}

	if nonce, err := chain.Client().Nonce(ctx, alice.Address()); err != nil || nonce != 0 {
		t.Fatalf("unexpected broadcast, nonce = %d, %v", nonce, err)
	}

	if _, err := db.ExecContext(ctx, "ALTER TABLE evmkit_entries "+dropCheck+" reject_test_attempt"); err != nil {
		t.Fatal(err)
	}

	signed, err := wallet.Prepare(ctx, payment, evmkit.Key("write-failure"))
	if err != nil || signed.Nonce() != 0 {
		t.Fatalf("prepared after rollback = %v, %v", signed, err)
	}
}

func TestMySQLMigrationPreservesLegacyHistory(t *testing.T) {
	db, store := mysqlStore(t, isolatedMySQL(t))
	ctx := t.Context()

	// This is the table created by the original MySQL journal.
	if _, err := db.ExecContext(ctx, `CREATE TABLE evmkit_entries (
		chain_id VARCHAR(20) NOT NULL,
		sender VARCHAR(42) NOT NULL,
		tx_hash VARCHAR(66) NOT NULL,
		payment_key VARCHAR(64),
		nonce_value VARCHAR(20) NOT NULL,
		entry_state VARCHAR(16) NOT NULL,
		entry_json LONGTEXT NOT NULL,
		PRIMARY KEY(chain_id,sender,tx_hash),
		UNIQUE(chain_id,sender,payment_key)
	) ENGINE=InnoDB`); err != nil {
		t.Fatal(err)
	}

	entry := evmkit.Entry{
		ChainID: 1337,
		From:    common.HexToAddress("0xa"),
		Nonce:   10,
		Key:     "legacy",
		Hash:    common.HexToHash("0x1"),
		Signed:  []byte{1},
		State:   evmkit.EntryFinal,
	}
	if err := store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}

	got, found, err := store.ByKey(ctx, entry.From, entry.Key)
	if err != nil || !found || got.Hash != entry.Hash || got.State != evmkit.EntryFinal {
		t.Fatalf("migrated attempt = %+v, %t, %v", got, found, err)
	}

	if _, err := store.Update(ctx, entry.From, func(account evmkit.AccountStore) (evmkit.Entry, error) {
		nonce, err := account.NextNonce(ctx)
		if err != nil || nonce != 11 {
			t.Fatalf("migrated nonce = %d, %v", nonce, err)
		}

		return evmkit.Entry{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}
