// Command project runs the reference event projections with application-owned
// SQL tables. See docs/indexer.md for schema and environment setup.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/deployment"
	registry "github.com/bpradana/evmkit/docs/examples/indexregistry"
	transfers "github.com/bpradana/evmkit/docs/examples/indextransfers"
	"github.com/bpradana/evmkit/indexer"
	"github.com/bpradana/evmkit/indexer/orm"
	"github.com/ethereum/go-ethereum/common"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type config struct {
	mode              string
	name              string
	address           string
	second            string
	recipient         string
	start             uint64
	manifest          string
	alias             string
	explicitStart     bool
	once              bool
	projectionVersion string
}

func main() {
	var cfg config

	flag.StringVar(&cfg.mode, "mode", "registry", "registry, transfers, factory, bun, gorm, or pgx")
	flag.StringVar(&cfg.name, "name", "example", "Unique projection identity")
	flag.StringVar(&cfg.address, "address", "", "Contract address")
	flag.StringVar(&cfg.second, "second", "", "Optional second ERC-20 address")
	flag.StringVar(&cfg.recipient, "recipient", "", "ERC-20 recipient filter")
	flag.Uint64Var(&cfg.start, "from", 0, "Inclusive starting block")
	flag.StringVar(&cfg.manifest, "manifest", "", "Optional deployment manifest path")
	flag.StringVar(&cfg.alias, "deployment", "", "Deployment alias in the manifest")
	flag.BoolVar(&cfg.once, "once", false, "Synchronize once and exit")
	flag.Parse()
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "from" {
			cfg.explicitStart = true
		}
	})

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if err := run(ctx, cfg); err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config) error {
	if (cfg.manifest == "") != (cfg.alias == "") || cfg.manifest != "" && cfg.address != "" {
		return errors.New("provide an address, or a manifest and deployment alias")
	}

	var (
		address common.Address
		err     error
	)

	if cfg.manifest == "" {
		address, err = evmkit.ParseAddress(cfg.address)
		if err != nil {
			return err
		}
	}

	dsn, rpc := os.Getenv("EVM_INDEXER_DSN"), os.Getenv("EVM_RPC")
	if dsn == "" || rpc == "" {
		return errors.New("set EVM_INDEXER_DSN and EVM_RPC")
	}

	client, err := evmkit.Dial(ctx, rpc, evmkit.WithReadOnly())
	if err != nil {
		return err
	}
	defer func() {
		_ = client.Close()
	}()

	if cfg.manifest != "" {
		m, err := deployment.Load(cfg.manifest)
		if err != nil {
			return err
		}

		var override *uint64
		if cfg.explicitStart {
			override = &cfg.start
		}

		record, start, err := m.IndexerSource(ctx, client, cfg.alias, override, deployment.VerifyOptions{})
		if err != nil {
			return err
		}

		address, cfg.start = record.Address, start
		if record.ABIHash != nil {
			cfg.projectionVersion = record.ABIHash.Hex()
		}
	}

	if cfg.mode == "pgx" {
		db, err := pgxpool.New(ctx, dsn)
		if err != nil {
			return err
		}
		defer db.Close()

		return runNative(ctx, client, orm.PGX(db), cfg, address, func(ctx context.Context, tx pgx.Tx, r registration) error {
			_, err := tx.Exec(ctx, "INSERT INTO registrations (hash,block_number) VALUES ($1,$2)", r.Hash, int64(r.BlockNumber))

			return err
		})
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() {
		_ = db.Close()
	}()

	var idx *indexer.Indexer[*sql.Tx]

	switch cfg.mode {
	case "registry":
		idx, err = registry.RegistryIndexer(client, db, cfg.name, address, cfg.start)
	case "factory":
		idx, err = registry.FactoryIndexer(client, db, cfg.name, address, cfg.start)
	case "transfers":
		recipient, err := evmkit.ParseAddress(cfg.recipient)
		if err != nil {
			return err
		}

		deployments := []indexer.Deployment{
			{
				Address:    address,
				StartBlock: cfg.start,
			},
		}
		if cfg.second != "" {
			second, err := evmkit.ParseAddress(cfg.second)
			if err != nil {
				return err
			}

			deployments = append(deployments, indexer.Deployment{
				Address:    second,
				StartBlock: cfg.start,
			})
		}

		idx, err = transfers.TransfersIndexer(client, db, cfg.name, deployments, recipient)
		if err != nil {
			return err
		}

		return start(ctx, idx, cfg.once)
	case "bun":
		db := bun.NewDB(db, pgdialect.New())

		return runNative(ctx, client, orm.Bun(db), cfg, address, func(ctx context.Context, tx bun.Tx, r registration) error {
			_, err := tx.NewInsert().Model(&r).Exec(ctx)

			return err
		})
	case "gorm":
		db, err := gorm.Open(postgres.New(postgres.Config{
			Conn: db,
		}))
		if err != nil {
			return err
		}

		return runNative(ctx, client, orm.GORM(db), cfg, address, func(ctx context.Context, tx *gorm.DB, r registration) error {
			return tx.WithContext(ctx).Create(&r).Error
		})
	default:
		return fmt.Errorf("unknown projection mode %q", cfg.mode)
	}

	if err != nil {
		return err
	}

	return start(ctx, idx, cfg.once)
}

type registration struct {
	Hash        string
	BlockNumber uint64
}

func runNative[T any](ctx context.Context, client *evmkit.Client, adapter indexer.Adapter[T], cfg config, address common.Address, insert func(context.Context, T, registration) error) error {
	idx, err := indexer.NewWithAdapter(client, adapter, indexer.Config{
		Name:              cfg.name,
		ProjectionVersion: cfg.projectionVersion,
	})
	if err != nil {
		return err
	}

	if err := idx.Register(registry.Index(address, cfg.start, registry.OnHashRegistered(func(ctx context.Context, tx T, event contract.Event[registry.HashRegisteredEvent]) error {
		return insert(ctx, tx, registration{
			Hash:        common.Hash(event.Value.Hash).Hex(),
			BlockNumber: event.Raw.BlockNumber,
		})
	}))); err != nil {
		return err
	}

	return start(ctx, idx, cfg.once)
}

func start[T any](ctx context.Context, idx *indexer.Indexer[T], once bool) error {
	if err := idx.Migrate(ctx); err != nil {
		return err
	}

	if once {
		return idx.Sync(ctx)
	}

	return idx.Run(ctx)
}
