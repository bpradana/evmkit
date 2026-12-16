// Command ponder is the evmkit workload for the historical mainnet benchmark.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	bindings "github.com/bpradana/evmkit/docs/examples/indextransfers"
	"github.com/bpradana/evmkit/indexer"
	"github.com/ethereum/go-ethereum/common"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const first, last = 24_000_000, 24_000_031

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	if err := run(ctx, os.Getenv("BENCH_RPC"), os.Getenv("DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, endpoint, dsn string) error {
	if endpoint == "" || dsn == "" {
		return errors.New("BENCH_RPC and DATABASE_URL are required")
	}

	client, err := evmkit.Dial(ctx, endpoint, evmkit.WithReadOnly())
	if err != nil {
		return err
	}
	defer func() {
		_ = client.Close()
	}()

	if client.ChainID() != 1 {
		return evmkit.ErrWrongChain
	}

	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() {
		_ = db.Close()
	}()

	if _, err := db.ExecContext(ctx, `CREATE TABLE public.transfers (
		id text PRIMARY KEY, block_number bigint NOT NULL, sender text NOT NULL, recipient text NOT NULL, amount text NOT NULL
	)`); err != nil {
		return err
	}

	type phase struct {
		Count        int     `json:"count"`
		Milliseconds float64 `json:"milliseconds"`
	}

	phases := make(map[string]phase)

	idx, err := indexer.New(client, db, indexer.Config{
		Name:       "usdc",
		BlockRange: 32,
		Observe: func(o indexer.Observation) {
			switch o.Operation {
			case "canonical_recheck", "block_commit":
				p := phases[o.Operation]
				p.Count++
				p.Milliseconds += o.Duration.Seconds() * 1_000
				phases[o.Operation] = p
			}
		},
	})
	if err != nil {
		return err
	}

	if err := idx.Migrate(ctx); err != nil {
		return err
	}

	transfer := bindings.OnTransfer(func(ctx context.Context, tx *sql.Tx, event contract.Event[bindings.TransferEvent]) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO public.transfers (id,block_number,sender,recipient,amount)
			VALUES ($1,$2,$3,$4,$5)`,
			fmt.Sprintf("%s:%d", event.Raw.BlockHash.Hex(), event.Raw.Index), int64(event.Raw.BlockNumber),
			strings.ToLower(event.Value.From.Hex()), strings.ToLower(event.Value.To.Hex()), event.Value.Value.String())

		return err
	})
	if err := idx.Register(bindings.Index(common.HexToAddress("0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"), first, transfer)); err != nil {
		return err
	}

	if err := idx.SyncTo(ctx, last); err != nil {
		return err
	}

	return json.NewEncoder(os.Stdout).Encode(phases)
}
