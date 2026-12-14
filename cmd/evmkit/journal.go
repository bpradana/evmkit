package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/journal/redis"
	"github.com/ethereum/go-ethereum/common"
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
	)

	cmd := &cobra.Command{
		Use:   "journal",
		Short: "Inspect or repair a Redis transaction journal",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return errors.New("journal: expected ls or repair")
		},
	}
	flags := cmd.PersistentFlags()
	flags.StringVar(&opts.storeURL, "store", os.Getenv("EVM_JOURNAL"), "Redis URL")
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
		Short: "Repair unresolved journal transactions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return repairJournal(cmd.Context(), opts, endpoint, keyName)
		},
	}
	repair.Flags().StringVar(&endpoint, "rpc", os.Getenv("EVM_RPC"), "RPC URL")
	repair.Flags().StringVar(&keyName, "key-env", "PRIVATE_KEY", "Private-key environment variable name")

	cmd.AddCommand(list, repair)

	return cmd
}

func (o journalOptions) withStore(ctx context.Context, action func(context.Context, *redisjournal.RedisStore) error) error {
	if o.storeURL == "" || o.chainID == 0 {
		return errors.New("journal: --store and --chain-id are required")
	}

	config, err := redis.ParseURL(o.storeURL)
	if err != nil {
		return errors.New("journal: expected a redis:// or rediss:// store URL")
	}

	backend := redis.NewClient(config)
	defer func() {
		_ = backend.Close()
	}()

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	return action(ctx, redisjournal.New(backend, o.prefix, o.chainID))
}

func listJournal(ctx context.Context, output io.Writer, opts journalOptions, sender string) error {
	return opts.withStore(ctx, func(ctx context.Context, store *redisjournal.RedisStore) error {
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

func repairJournal(ctx context.Context, opts journalOptions, endpoint, keyName string) error {
	return opts.withStore(ctx, func(ctx context.Context, store *redisjournal.RedisStore) error {
		if endpoint == "" {
			return errors.New("journal repair: --rpc is required")
		}

		signer, err := evmkit.PrivateKeyFromEnv(keyName)
		if err != nil {
			return err
		}

		c, err := evmkit.NewFromConfig(ctx, evmkit.Config{
			RPC:     []string{endpoint},
			ChainID: opts.chainID,
		}, evmkit.WithJournal(store))
		if err != nil {
			return err
		}
		defer func() {
			_ = c.Close()
		}()

		return c.WithSigner(signer).Repair(ctx)
	})
}
