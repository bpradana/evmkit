package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/journal/redis"
	"github.com/bpradana/evmkit/journal/sql"
	"github.com/ethereum/go-ethereum/common"
	_ "github.com/lib/pq" // Register the CLI PostgreSQL driver.
	"github.com/redis/go-redis/v9"
	"github.com/spf13/cobra"
)

type journalOptions struct {
	storeURL string
	prefix   string
	chainID  uint64
}

func newJournalCommand() *cobra.Command {
	var (
		opts     journalOptions
		sender   string
		endpoint string
		keyName  string
		execute  bool
		fillGaps bool
	)

	cmd := &cobra.Command{
		Use:   "journal",
		Short: "Inspect or repair a PostgreSQL or Redis transaction store",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return errors.New("journal: expected ls or repair")
		},
	}
	flags := cmd.PersistentFlags()
	flags.StringVar(&opts.storeURL, "store", os.Getenv("EVM_JOURNAL"), "PostgreSQL or Redis URL")
	flags.StringVar(&opts.prefix, "prefix", "evmkit", "Redis journal prefix")
	flags.Uint64Var(&opts.chainID, "chain-id", 0, "Journal chain ID")

	list := &cobra.Command{
		Use:   "ls",
		Short: "List unresolved journal transactions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listJournal(cmd.Context(), cmd.OutOrStdout(), opts, sender)
		},
	}
	list.Flags().StringVar(&sender, "from", "", "Sender address")

	repair := &cobra.Command{
		Use:   "repair",
		Short: "Preview or repair unresolved journal transactions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return repairJournal(cmd.Context(), cmd.OutOrStdout(), opts, endpoint, keyName, sender, execute, fillGaps)
		},
	}
	repair.Flags().StringVar(&endpoint, "rpc", os.Getenv("EVM_RPC"), "RPC URL")
	repair.Flags().StringVar(&sender, "from", "", "Sender address for preview without a private key")
	repair.Flags().BoolVar(&execute, "execute", false, "Rebroadcast the stored signed transactions")
	repair.Flags().BoolVar(&fillGaps, "fill-gaps", false, "Authorize gas-consuming nonce gap transfers with --execute")
	repair.Flags().StringVar(&keyName, "key-env", "PRIVATE_KEY", "Private-key environment variable name")

	cmd.AddCommand(list, repair)

	return cmd
}

func (o journalOptions) withStore(ctx context.Context, action func(context.Context, evmkit.Journal) error) error {
	if o.storeURL == "" || o.chainID == 0 {
		return errors.New("journal: --store and --chain-id are required")
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if strings.HasPrefix(o.storeURL, "postgresql://") || strings.HasPrefix(o.storeURL, "postgres://") {
		db, err := sql.Open("postgres", o.storeURL)
		if err != nil {
			return errors.New("journal: invalid PostgreSQL store URL")
		}

		err = action(ctx, sqljournal.NewPostgreSQL(db, o.chainID))

		return errors.Join(err, db.Close())
	}

	config, err := redis.ParseURL(o.storeURL)
	if err != nil {
		return errors.New("journal: expected a postgres://, redis:// or rediss:// store URL")
	}

	backend := redis.NewClient(config)
	defer func() {
		_ = backend.Close()
	}()

	return action(ctx, redisjournal.New(backend, o.prefix, o.chainID))
}

func listJournal(ctx context.Context, output io.Writer, opts journalOptions, sender string) error {
	return opts.withStore(ctx, func(ctx context.Context, store evmkit.Journal) error {
		address, err := evmkit.ParseAddress(sender)
		if err != nil {
			return err
		}

		entries, err := store.Open(ctx, address)
		if err != nil {
			return err
		}

		type row struct {
			Hash  common.Hash
			Nonce uint64
			State evmkit.EntryState
		}

		rows := make([]row, 0, len(entries))
		for _, entry := range entries {
			rows = append(rows, row{
				Hash:  entry.Hash,
				Nonce: entry.Nonce,
				State: entry.State,
			})
		}

		out := json.NewEncoder(output)
		out.SetIndent("", "  ")

		return out.Encode(rows)
	})
}

func repairJournal(ctx context.Context, out io.Writer, opts journalOptions, endpoint, keyName, sender string, execute, fillGaps bool) error {
	if fillGaps && !execute {
		return errors.New("journal repair: --fill-gaps requires --execute")
	}

	return opts.withStore(ctx, func(ctx context.Context, store evmkit.Journal) error {
		if endpoint == "" {
			return errors.New("journal repair: --rpc is required")
		}

		configuration := evmkit.WithJournal(store)
		if atomicStore, ok := store.(evmkit.Store); ok {
			configuration = evmkit.WithStore(atomicStore)
		}

		c, err := evmkit.NewFromConfig(ctx, evmkit.Config{
			RPC:     []string{endpoint},
			ChainID: opts.chainID,
		}, configuration)
		if err != nil {
			return err
		}
		defer func() {
			_ = c.Close()
		}()

		if !execute {
			address, err := evmkit.ParseAddress(sender)
			if err != nil {
				return fmt.Errorf("journal repair preview requires --from: %w", err)
			}

			plan, err := c.PlanRepair(ctx, address)
			if err != nil {
				return err
			}

			return writeJSON(out, plan)
		}

		signer, err := evmkit.PrivateKeyFromEnv(keyName)
		if err != nil {
			return err
		}

		wallet := c.WithSigner(signer)

		if fillGaps {
			return wallet.Repair(ctx, evmkit.FillNonceGaps())
		}

		return wallet.Repair(ctx)
	})
}
