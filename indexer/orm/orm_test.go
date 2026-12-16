package orm_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	registry "github.com/bpradana/evmkit/docs/examples/indexregistry"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/indexer"
	"github.com/bpradana/evmkit/indexer/orm"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/mysqldialect"
	"github.com/uptrace/bun/dialect/pgdialect"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func postgresFixture(t testing.TB) (*sql.DB, string) {
	t.Helper()

	raw := os.Getenv("EVM_TEST_POSTGRES")
	if raw == "" {
		t.Skip("set EVM_TEST_POSTGRES to a PostgreSQL URL")
	}

	admin, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = admin.Close()
	})

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}

	schema := fmt.Sprintf("indexer_%x", suffix)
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

	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		t.Fatal("expected PostgreSQL URL")
	}

	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()

	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = db.Close()
	})

	return db, u.String()
}

func TestPostgreSQLAdapters(t *testing.T) {
	t.Run("sql", func(t *testing.T) {
		db, _ := postgresFixture(t)
		checkAdapter(t, db, indexer.PostgreSQL, indexer.SQL(db), func(ctx context.Context, tx *sql.Tx, value string) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO projection (value) VALUES ($1)", value)

			return err
		})
	})
	t.Run("bun", func(t *testing.T) {
		db, _ := postgresFixture(t)
		client := bun.NewDB(db, pgdialect.New())
		checkAdapter(t, db, indexer.PostgreSQL, orm.Bun(client), func(ctx context.Context, tx bun.Tx, value string) error {
			_, err := tx.NewInsert().Model(&projection{
				Value: value,
			}).ModelTableExpr("projection").Exec(ctx)

			return err
		})
	})
	t.Run("gorm", func(t *testing.T) {
		db, _ := postgresFixture(t)

		client, err := gorm.Open(postgres.New(postgres.Config{
			Conn: db,
		}))
		if err != nil {
			t.Fatal(err)
		}

		checkAdapter(t, db, indexer.PostgreSQL, orm.GORM(client), func(ctx context.Context, tx *gorm.DB, value string) error {
			return tx.WithContext(ctx).Table("projection").Create(&projection{
				Value: value,
			}).Error
		})
	})
	t.Run("pgx", func(t *testing.T) {
		db, dsn := postgresFixture(t)

		pool, err := pgxpool.New(t.Context(), dsn)
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(pool.Close)

		checkAdapter(t, db, indexer.PostgreSQL, orm.PGX(pool), func(ctx context.Context, tx pgx.Tx, value string) error {
			_, err := tx.Exec(ctx, "INSERT INTO projection (value) VALUES ($1)", value)

			return err
		})
	})
}

func mysqlFixture(t testing.TB) *sql.DB {
	t.Helper()

	raw := os.Getenv("EVM_TEST_MYSQL")
	if raw == "" {
		t.Skip("set EVM_TEST_MYSQL to a MySQL 8.4 DSN")
	}

	config, err := mysql.ParseDSN(raw)
	if err != nil {
		t.Fatal(err)
	}

	admin, err := sql.Open("mysql", raw)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = admin.Close()
	})

	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		t.Fatal(err)
	}

	database := fmt.Sprintf("indexer_%x", suffix)
	if _, err := admin.ExecContext(t.Context(), "CREATE DATABASE "+database); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if _, err := admin.ExecContext(ctx, "DROP DATABASE "+database); err != nil {
			t.Error(err)
		}
	})

	config.DBName = database
	config.ParseTime = true

	db, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = db.Close()
	})

	return db
}

func TestMySQLAdapters(t *testing.T) {
	t.Run("sql", func(t *testing.T) {
		db := mysqlFixture(t)
		checkAdapter(t, db, indexer.MySQL, indexer.SQL(db), func(ctx context.Context, tx *sql.Tx, value string) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO projection (value) VALUES (?)", value)

			return err
		})
	})
	t.Run("bun", func(t *testing.T) {
		db := mysqlFixture(t)
		client := bun.NewDB(db, mysqldialect.New())
		checkAdapter(t, db, indexer.MySQL, orm.Bun(client), func(ctx context.Context, tx bun.Tx, value string) error {
			_, err := tx.NewInsert().Model(&projection{
				Value: value,
			}).ModelTableExpr("projection").Exec(ctx)

			return err
		})
	})
	t.Run("gorm", func(t *testing.T) {
		db := mysqlFixture(t)

		client, err := gorm.Open(gormmysql.New(gormmysql.Config{
			Conn: db,
		}))
		if err != nil {
			t.Fatal(err)
		}

		checkAdapter(t, db, indexer.MySQL, orm.GORM(client), func(ctx context.Context, tx *gorm.DB, value string) error {
			return tx.WithContext(ctx).Table("projection").Create(&projection{
				Value: value,
			}).Error
		})
	})
}

type projection struct {
	Value string
}

type lostCommit[T any] struct {
	indexer.Adapter[T]
	armed bool
}

func (a *lostCommit[T]) Transact(ctx context.Context, apply func(T, indexer.Queries) error) error {
	err := a.Adapter.Transact(ctx, apply)
	if a.armed {
		a.armed = false

		if err == nil {
			return errors.New("commit acknowledgment lost")
		}
	}

	return err
}

func checkAdapter[T any](t *testing.T, db *sql.DB, dialect indexer.Dialect, adapter indexer.Adapter[T], insert func(context.Context, T, string) error) {
	t.Helper()

	ctx := t.Context()
	if _, err := db.ExecContext(ctx, "CREATE TABLE projection (value varchar(66) PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	chain := evmtest.New(t)
	address, first, hash := registryEvent(t, chain)
	cfg := indexer.Config{
		Name:     "registry",
		Dialect:  dialect,
		Finality: indexer.Confirmations(1),
	}
	failure := errors.New("handler rejected event")

	var handlerFails = true

	wire := &lostCommit[T]{
		Adapter: adapter,
	}

	handler := func(ctx context.Context, tx T, event contract.Event[registry.HashRegisteredEvent]) error {
		if event.Value.Hash != hash || event.Raw.Address != address || event.Raw.BlockNumber != first {
			t.Fatalf("unexpected event: %+v", event)
		}

		if err := insert(ctx, tx, common.Hash(event.Value.Hash).Hex()); err != nil {
			return err
		}

		if handlerFails {
			return failure
		}

		wire.armed = true

		return nil
	}
	create := func(client *evmkit.Client) *indexer.Indexer[T] {
		t.Helper()

		idx, err := indexer.NewWithAdapter(client, wire, cfg)
		if err != nil {
			t.Fatal(err)
		}

		if err := idx.Register(registry.Index(address, first, registry.OnHashRegistered(handler))); err != nil {
			t.Fatal(err)
		}

		return idx
	}

	idx := create(chain.Client())
	if err := idx.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if err := idx.Sync(ctx); !errors.Is(err, failure) {
		t.Fatalf("handler failure = %v", err)
	}

	assertProjection(t, db, 0)

	status, err := idx.Status(ctx)
	if err != nil || status.Checkpoint != nil {
		t.Fatalf("rollback checkpoint = %+v, %v", status, err)
	}

	handlerFails = false
	replica := create(chain.Client())
	pause := func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			if req.Method == "eth_getLogs" {
				if err := replica.Sync(ctx); !errors.Is(err, indexer.ErrBusy) {
					return nil, fmt.Errorf("standby did not observe active lease: %w", err)
				}

				if _, err := db.ExecContext(ctx, "UPDATE evmkit_indexer_checkpoints SET lease_until=NULL WHERE name='registry'"); err != nil {
					return nil, err
				}

				if err := replica.Sync(ctx); err != nil {
					return nil, err
				}
			}

			return next(ctx, req)
		}
	}

	client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithMiddleware(pause))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	if err := create(client).Sync(ctx); !errors.Is(err, indexer.ErrLeadership) {
		t.Fatalf("stale leader = %v", err)
	}

	for range 2 {
		idx = create(chain.Client())
		if err := idx.Sync(ctx); err != nil {
			t.Fatal(err)
		}

		assertProjection(t, db, 1)

		status, err = idx.Status(ctx)
		if err != nil || status.Checkpoint == nil || status.Checkpoint.Number != first {
			t.Fatalf("committed checkpoint = %+v, %v", status, err)
		}
	}

	chain.Mine(3)

	if err := idx.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	status, err = idx.Status(ctx)
	if err != nil || status.Checkpoint == nil || status.Checkpoint.Number != first+3 {
		t.Fatalf("empty blocks checkpoint = %+v, %v", status, err)
	}

	assertProjection(t, db, 1)
}

func assertProjection(t *testing.T, db *sql.DB, want int) {
	t.Helper()

	var count int

	err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM projection").Scan(&count)
	if err != nil || count != want {
		t.Fatalf("projection rows = %d, %v, want %d", count, err, want)
	}
}

func deployEmitter(t testing.TB, chain *evmtest.Chain) common.Address {
	t.Helper()

	ctx := t.Context()
	w := chain.Client().WithSigner(chain.Account("alice"))
	selector := crypto.Keccak256Hash([]byte("HashRegistered(bytes32)"))
	runtime := append([]byte{0x5f, 0x35, 0x7f}, selector[:]...)
	runtime = append(runtime, 0x5f, 0x5f, 0xa2, 0x00)
	code := append([]byte{0x60, byte(len(runtime)), 0x60, 0x0a, 0x5f, 0x39, 0x60, byte(len(runtime)), 0x5f, 0xf3}, runtime...)

	deployment, err := w.DeployCode(ctx, code)
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	deployed, err := deployment.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}

	return deployed.ContractAddress
}

func registryEvent(t testing.TB, chain *evmtest.Chain) (common.Address, uint64, common.Hash) {
	t.Helper()

	ctx := t.Context()
	address := deployEmitter(t, chain)
	w := chain.Client().WithSigner(chain.Account("alice"))

	hash := crypto.Keccak256Hash([]byte("document"))

	pending, err := w.Send(ctx, evmkit.Tx{
		To:   address,
		Data: hash[:],
	})
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(2)

	receipt, err := pending.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}

	return address, receipt.BlockNumber.Uint64(), hash
}

func TestOptimisticDiscoveryAndRollback(t *testing.T) {
	for _, dialect := range []indexer.Dialect{indexer.PostgreSQL, indexer.MySQL} {
		name := "postgres"
		if dialect == indexer.MySQL {
			name = "mysql"
		}

		t.Run(name, func(t *testing.T) {
			testOptimisticDiscovery(t, dialect)
		})
	}
}

func testOptimisticDiscovery(t *testing.T, dialect indexer.Dialect) {
	t.Helper()

	var db *sql.DB
	if dialect == indexer.MySQL {
		db = mysqlFixture(t)
	} else {
		db, _ = postgresFixture(t)
	}

	ctx := t.Context()
	if _, err := db.ExecContext(ctx, "CREATE TABLE projected_logs (value varchar(66) PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	chain := evmtest.New(t)
	factory := deployEmitter(t, chain)
	child := deployEmitter(t, chain)
	parent := chain.Snapshot()

	height, err := chain.Client().BlockNumber(ctx)
	if err != nil {
		t.Fatal(err)
	}

	wallet := chain.Client().WithSigner(chain.Account("alice"))

	hash := crypto.Keccak256Hash([]byte("same-block child event"))
	if _, err := wallet.Send(ctx, evmkit.Tx{
		To:   child,
		Data: hash[:],
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := wallet.Send(ctx, evmkit.Tx{
		To:   factory,
		Data: common.LeftPadBytes(child[:], 32),
	}); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	placeholder := "$1"
	if dialect == indexer.MySQL {
		placeholder = "?"
	}

	applied, reverted := 0, 0
	failRollback := false
	failure := errors.New("rollback handler failed")
	source := registry.DiscoverHashRegistered(registry.Index[*sql.Tx](factory, height+1),
		func(event contract.Event[registry.HashRegisteredEvent]) (common.Address, error) {
			return common.BytesToAddress(event.Value.Hash[:]), nil
		},
		registry.RollbackHashRegistered(registry.OnHashRegistered(func(ctx context.Context, tx *sql.Tx, event contract.Event[registry.HashRegisteredEvent]) error {
			applied++
			_, err := tx.ExecContext(ctx, "INSERT INTO projected_logs VALUES ("+placeholder+")", common.Hash(event.Value.Hash).Hex())

			return err
		}), func(ctx context.Context, tx *sql.Tx, event contract.Event[registry.HashRegisteredEvent]) error {
			reverted++

			_, err := tx.ExecContext(ctx, "DELETE FROM projected_logs WHERE value="+placeholder, common.Hash(event.Value.Hash).Hex())
			if err == nil && failRollback {
				return failure
			}

			return err
		}),
	)

	newIndexer := func() *indexer.Indexer[*sql.Tx] {
		t.Helper()

		idx, err := indexer.New(chain.Client(), db, indexer.Config{
			Name:     "factory",
			Dialect:  dialect,
			Finality: indexer.Optimistic(10),
		})
		if err != nil {
			t.Fatal(err)
		}

		if err := idx.Register(source); err != nil {
			t.Fatal(err)
		}

		return idx
	}

	idx := newIndexer()
	if err := idx.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if err := idx.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	if applied != 1 {
		t.Fatalf("same-block child applications = %d", applied)
	}

	chain.ForkFrom(parent)
	chain.Mine(3)

	failRollback = true

	if err := idx.Sync(ctx); !errors.Is(err, failure) {
		t.Fatalf("interrupted rollback = %v", err)
	}

	if reverted != 1 {
		t.Fatalf("rollback invocations = %d", reverted)
	}

	var rows int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM projected_logs").Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("projected rows after aborted rollback = %d, %v", rows, err)
	}

	failRollback = false

	idx = newIndexer()
	if err := idx.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	if reverted != 2 {
		t.Fatalf("restart did not retry the rollback: %d", reverted)
	}

	status, err := idx.Status(ctx)
	if err != nil || status.Checkpoint == nil || status.Checkpoint.Number != height+3 {
		t.Fatalf("replacement checkpoint = %+v, %v", status, err)
	}
}

func TestContinuousIndexAndCachedReplay(t *testing.T) {
	db, _ := postgresFixture(t)
	chain := evmtest.New(t)
	address, first, hash := registryEvent(t, chain)

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	if _, err := db.ExecContext(ctx, "CREATE TABLE live_projection (value varchar(66) PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx, "CREATE TABLE replay_projection (value varchar(66) PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	create := func(cfg indexer.Config, table string) *indexer.Indexer[*sql.Tx] {
		t.Helper()

		idx, err := indexer.New(chain.Client(), db, cfg)
		if err != nil {
			t.Fatal(err)
		}

		err = idx.Register(registry.Index(address, first, registry.OnHashRegistered(func(ctx context.Context, tx *sql.Tx, event contract.Event[registry.HashRegisteredEvent]) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO "+table+" VALUES ($1)", common.Hash(event.Value.Hash).Hex())

			return err
		})))
		if err != nil {
			t.Fatal(err)
		}

		return idx
	}

	live := create(indexer.Config{
		Name:         "live",
		CacheLogs:    true,
		Finality:     indexer.Confirmations(1),
		PollInterval: 10 * time.Millisecond,
	}, "live_projection")
	if err := live.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		done <- live.Run(ctx)
	}()

	if err := live.WaitForBlock(ctx, first); err != nil {
		t.Fatal(err)
	}

	value := crypto.Keccak256Hash(hash[:])
	wallet := chain.Client().WithSigner(chain.Account("alice"))

	pending, err := wallet.Send(ctx, evmkit.Tx{
		To:   address,
		Data: value[:],
	})
	if err != nil {
		t.Fatal(err)
	}

	chain.Mine(2)

	receipt, err := pending.Wait(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if err := live.WaitForBlockHash(ctx, receipt.BlockNumber.Uint64(), receipt.BlockHash); err != nil {
		t.Fatal(err)
	}

	cancel()

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run cancellation = %v", err)
	}

	replay := create(indexer.Config{
		Name:              "replay",
		ReplayFrom:        "live",
		ProjectionVersion: "2",
		Finality:          indexer.Confirmations(1),
	}, "replay_projection")
	if err := replay.SyncTo(t.Context(), first); err != nil {
		t.Fatal(err)
	}

	bounded, err := replay.Status(t.Context())
	if err != nil || bounded.Checkpoint == nil || bounded.Checkpoint.Number != first {
		t.Fatalf("bounded replay = %+v, %v", bounded, err)
	}

	if err := replay.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM (SELECT * FROM live_projection INTERSECT SELECT * FROM replay_projection) matches").Scan(&count); err != nil || count != 2 {
		t.Fatalf("matching replay rows = %d, %v", count, err)
	}
}

func BenchmarkIndexHistoricalBlocks(b *testing.B) {
	for _, dialect := range []indexer.Dialect{indexer.PostgreSQL, indexer.MySQL} {
		name := "PostgreSQL"
		if dialect == indexer.MySQL {
			name = "MySQL"
		}

		b.Run(name, func(b *testing.B) {
			for _, density := range []int{1, 8} {
				b.Run(fmt.Sprintf("%d-logs-per-active-block", density), func(b *testing.B) {
					benchmarkHistory(b, dialect, density)
				})
			}
		})
	}
}

func benchmarkHistory(b *testing.B, dialect indexer.Dialect, density int) {
	b.Helper()

	var db *sql.DB
	if dialect == indexer.MySQL {
		db = mysqlFixture(b)
	} else {
		db, _ = postgresFixture(b)
	}

	ctx := b.Context()

	var rpcCalls atomic.Int64

	countRPC := func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			rpcCalls.Add(1)

			return next(ctx, req)
		}
	}
	chain := evmtest.New(b, evmkit.WithMiddleware(countRPC))
	address := deployEmitter(b, chain)

	start, err := chain.Client().BlockNumber(ctx)
	if err != nil {
		b.Fatal(err)
	}

	start++

	const blocks = 16

	w := chain.Client().WithSigner(chain.Account("alice"))

	for block := range blocks {
		if block%4 == 0 {
			for j := range density {
				value := crypto.Keccak256Hash([]byte(fmt.Sprintf("%d:%d", block, j)))
				if _, err := w.Send(ctx, evmkit.Tx{
					To:   address,
					Data: value[:],
				}); err != nil {
					b.Fatal(err)
				}
			}
		}

		chain.Mine(1)
	}

	chain.Mine(1)

	var (
		logs                    atomic.Int64
		handlerTime, commitTime time.Duration
	)

	rpcCalls.Store(0)

	b.ResetTimer()
	b.StopTimer()

	for n := range b.N {
		b.StopTimer()

		idx, err := indexer.New(chain.Client(), db, indexer.Config{
			Name:     fmt.Sprintf("bench-%d", n),
			Dialect:  dialect,
			Finality: indexer.Confirmations(1),
			Observe: func(obs indexer.Observation) {
				switch obs.Operation {
				case "handler":
					handlerTime += obs.Duration
				case "block_commit":
					commitTime += obs.Duration
				}
			},
		})
		if err != nil {
			b.Fatal(err)
		}

		if err := idx.Migrate(ctx); err != nil {
			b.Fatal(err)
		}

		err = idx.Register(registry.Index(address, start, registry.OnHashRegistered(func(ctx context.Context, tx *sql.Tx, _ contract.Event[registry.HashRegisteredEvent]) error {
			logs.Add(1)

			_, err := tx.ExecContext(ctx, "SELECT 1")

			return err
		})))
		if err != nil {
			b.Fatal(err)
		}

		b.StartTimer()

		if err := idx.Sync(ctx); err != nil {
			b.Fatal(err)
		}
	}

	b.StopTimer()

	if want := int64(b.N * (blocks / 4) * density); logs.Load() != want {
		b.Fatalf("logs = %d, want %d", logs.Load(), want)
	}

	b.ReportAllocs()
	b.ReportMetric(float64(b.N*blocks)/b.Elapsed().Seconds(), "blocks/s")
	b.ReportMetric(float64(logs.Load())/b.Elapsed().Seconds(), "events/s")
	b.ReportMetric(float64(rpcCalls.Load())*1000/float64(b.N*blocks), "rpc/1000blocks")
	b.ReportMetric(float64(handlerTime.Microseconds())/float64(logs.Load()), "handler-us/event")
	b.ReportMetric(float64(commitTime.Microseconds())/float64(b.N*blocks), "commit-us/block")
}

func TestRangeFallbackFromProviderLimit(t *testing.T) {
	db, _ := postgresFixture(t)
	ctx := t.Context()
	chain := evmtest.New(t)
	address, first, _ := registryEvent(t, chain)
	chain.Mine(6)

	var (
		limited atomic.Int64
		seen    atomic.Int64
	)

	provider := func(next evmkit.Handler) evmkit.Handler {
		return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
			switch req.Method {
			case "eth_getBlockByNumber":
				tag, err := json.Marshal(req.Params[0])
				if err != nil {
					return nil, err
				}

				if string(tag) == `"finalized"` {
					copy := *req
					copy.Params = slices.Clone(req.Params)
					copy.Params[0] = "latest"

					return next(ctx, &copy)
				}
			case "eth_getLogs":
				data, err := json.Marshal(req.Params[0])
				if err != nil {
					return nil, err
				}

				meta := struct {
					From string `json:"fromBlock"`
					To   string `json:"toBlock"`
				}{}
				if err := json.Unmarshal(data, &meta); err != nil {
					return nil, err
				}

				if meta.From != meta.To {
					limited.Add(1)

					return &evmkit.Response{
						Err: &evmkit.RPCError{
							Code:    -32005,
							Message: "block range too large",
						},
					}, nil
				}
			}

			return next(ctx, req)
		}
	}

	client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithMiddleware(provider))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	idx, err := indexer.New(client, db, indexer.Config{
		Name:       "range",
		BlockRange: 8,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := idx.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	if err := idx.Register(registry.Index(address, first, registry.OnHashRegistered(func(context.Context, *sql.Tx, contract.Event[registry.HashRegisteredEvent]) error {
		seen.Add(1)

		return nil
	}))); err != nil {
		t.Fatal(err)
	}

	if err := idx.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	if limited.Load() == 0 || seen.Load() != 1 {
		t.Fatalf("range limit errors = %d, delivered = %d", limited.Load(), seen.Load())
	}
}

func TestRangeCanonicalVerification(t *testing.T) {
	for _, test := range []struct {
		name        string
		finality    indexer.Finality
		badParent   bool
		changedTail bool
		rechecks    int
	}{
		{
			name:     "finalized range",
			finality: indexer.Finalized,
			rechecks: 1,
		},
		{
			name:     "safe range",
			finality: indexer.Safe,
			rechecks: 4,
		},
		{
			name:      "broken ancestry",
			finality:  indexer.Finalized,
			badParent: true,
		},
		{
			name:        "changed tail",
			finality:    indexer.Finalized,
			changedTail: true,
			rechecks:    1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, _ := postgresFixture(t)
			ctx := t.Context()
			chain := evmtest.New(t)
			address, first, _ := registryEvent(t, chain)
			chain.Mine(3)

			tail := first + 3

			var tailReads atomic.Int32

			provider := func(next evmkit.Handler) evmkit.Handler {
				return func(ctx context.Context, req *evmkit.Request) (*evmkit.Response, error) {
					if req.Method != "eth_getBlockByNumber" {
						return next(ctx, req)
					}

					rawTag, err := json.Marshal(req.Params[0])
					if err != nil {
						return nil, err
					}

					tag := string(rawTag)
					if tag == `"finalized"` || tag == `"safe"` {
						copy := *req
						copy.Params = slices.Clone(req.Params)
						copy.Params[0] = "latest"

						return next(ctx, &copy)
					}

					brokenParent := test.badParent && tag == fmt.Sprintf(`"0x%x"`, first+1)

					var changedTail bool
					if test.changedTail && tag == fmt.Sprintf(`"0x%x"`, tail) {
						fullBlock, err := json.Marshal(req.Params[1])
						if err != nil {
							return nil, err
						}

						changedTail = string(fullBlock) == "false" && tailReads.Add(1) == 2
					}

					res, err := next(ctx, req)
					if err != nil || res.Err != nil || !brokenParent && !changedTail {
						return res, err
					}

					var block map[string]json.RawMessage
					if err := json.Unmarshal(res.Result, &block); err != nil {
						return nil, err
					}

					if brokenParent {
						block["parentHash"] = json.RawMessage(`"0x0000000000000000000000000000000000000000000000000000000000000000"`)
					} else {
						block["extraData"] = json.RawMessage(`"0x01"`)
					}

					res.Result, err = json.Marshal(block)

					return res, err
				}
			}

			client, err := evmkit.Dial(ctx, chain.URL(), evmkit.WithTransport(chain.Transport()), evmkit.WithMiddleware(provider))
			if err != nil {
				t.Fatal(err)
			}

			t.Cleanup(func() {
				_ = client.Close()
			})

			var rechecks, handled int

			idx, err := indexer.New(client, db, indexer.Config{
				Name:       "range",
				Finality:   test.finality,
				BlockRange: 4,
				Observe: func(o indexer.Observation) {
					if o.Operation == "canonical_recheck" {
						rechecks++
					}
				},
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := idx.Migrate(ctx); err != nil {
				t.Fatal(err)
			}

			event := registry.OnHashRegistered(func(context.Context, *sql.Tx, contract.Event[registry.HashRegisteredEvent]) error {
				handled++

				return nil
			})
			if err := idx.Register(registry.Index(address, first, event)); err != nil {
				t.Fatal(err)
			}

			err = idx.SyncTo(ctx, tail)

			status, statusErr := idx.Status(ctx)
			if statusErr != nil {
				t.Fatal(statusErr)
			}

			if rechecks != test.rechecks {
				t.Fatalf("rechecks = %d, want %d", rechecks, test.rechecks)
			}

			if test.badParent || test.changedTail {
				if !errors.Is(err, indexer.ErrCanonical) || handled != 0 || status.Checkpoint != nil {
					t.Fatalf("mismatch: err = %v, handled = %d, checkpoint = %v", err, handled, status.Checkpoint)
				}

				return
			}

			if err != nil || handled != 1 || status.Checkpoint == nil || status.Checkpoint.Number != tail {
				t.Fatalf("sync: err = %v, handled = %d, checkpoint = %v", err, handled, status.Checkpoint)
			}
		})
	}
}

func TestCrashBeforeBlockCommit(t *testing.T) {
	db, dsn := postgresFixture(t)

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	chain := evmtest.New(t)
	address, first, _ := registryEvent(t, chain)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(w, "invalid RPC body", http.StatusBadRequest)
			return
		}

		reply, err := chain.Transport().RoundTrip(r.Context(), chain.URL(), body)
		if err != nil {
			http.Error(w, "RPC unavailable", http.StatusServiceUnavailable)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(reply)
	}))
	t.Cleanup(server.Close)

	if _, err := db.ExecContext(ctx, "CREATE TABLE projection (value varchar(66) PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	base, err := indexer.New(chain.Client(), db, indexer.Config{
		Name:     "crash",
		Finality: indexer.Confirmations(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := base.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	run := func(mode string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestIndexerProcessWorker$")

		cmd.Env = append(os.Environ(), "EVM_INDEXER_PROCESS_MODE="+mode, "EVM_INDEXER_PROCESS_DSN="+dsn,
			"EVM_INDEXER_PROCESS_RPC="+server.URL, "EVM_INDEXER_PROCESS_ADDRESS="+address.Hex(),
			"EVM_INDEXER_PROCESS_START="+strconv.FormatUint(first, 10))

		return cmd.CombinedOutput()
	}

	out, err := run("crash")

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 27 {
		t.Fatalf("expected worker to exit during handler: %v\n%s", err, out)
	}

	assertProjection(t, db, 0)

	status, err := base.Status(ctx)
	if err != nil || status.Checkpoint != nil {
		t.Fatalf("worker committed before crashing: %+v, %v", status, err)
	}

	// Expire the crashed owner's lease using the database clock.
	if _, err := db.ExecContext(ctx, "UPDATE evmkit_indexer_checkpoints SET lease_until=clock_timestamp() WHERE name='crash'"); err != nil {
		t.Fatal(err)
	}

	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			if out, err := run("resume"); err != nil {
				t.Errorf("resume worker: %v\n%s", err, out)
			}
		})
	}

	workers.Wait()
	assertProjection(t, db, 1)

	status, err = base.Status(ctx)
	if err != nil || status.Checkpoint == nil || status.Checkpoint.Number != first {
		t.Fatalf("restart checkpoint: %+v, %v", status, err)
	}
}

func TestIndexerProcessWorker(t *testing.T) {
	mode := os.Getenv("EVM_INDEXER_PROCESS_MODE")
	if mode == "" {
		t.Skip("worker is executed by crash recovery test")
	}

	ctx := t.Context()

	client, err := evmkit.Dial(ctx, os.Getenv("EVM_INDEXER_PROCESS_RPC"), evmkit.WithReadOnly())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = client.Close()
	})

	db, err := sql.Open("pgx", os.Getenv("EVM_INDEXER_PROCESS_DSN"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = db.Close()
	})

	idx, err := indexer.New(client, db, indexer.Config{
		Name:     "crash",
		Finality: indexer.Confirmations(1),
	})
	if err != nil {
		t.Fatal(err)
	}

	first, err := strconv.ParseUint(os.Getenv("EVM_INDEXER_PROCESS_START"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}

	source := registry.Index(common.HexToAddress(os.Getenv("EVM_INDEXER_PROCESS_ADDRESS")), first,
		registry.OnHashRegistered(func(ctx context.Context, tx *sql.Tx, event contract.Event[registry.HashRegisteredEvent]) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO projection VALUES ($1)", common.Hash(event.Value.Hash).Hex())
			if err == nil && mode == "crash" {
				os.Exit(27)
			}

			return err
		}))
	if err := idx.Register(source); err != nil {
		t.Fatal(err)
	}

	if err := idx.Sync(ctx); err != nil && !errors.Is(err, indexer.ErrBusy) {
		t.Fatal(err)
	}
}
