package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/journal"
	"github.com/ethereum/go-ethereum/common"
	"github.com/redis/go-redis/v9"
)

func manageJournal(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: evmkit journal <ls|repair> [flags]")
	}

	operation := args[0]
	if operation != "ls" && operation != "repair" {
		return errors.New("journal: expected ls or repair")
	}

	flags := flag.NewFlagSet("journal "+operation, flag.ContinueOnError)
	storeURL := flags.String("store", os.Getenv("EVM_JOURNAL"), "Redis URL")
	prefix := flags.String("prefix", "evmkit", "Redis journal prefix")
	sender := flags.String("from", "", "sender address for ls")
	chainID := flags.Uint64("chain-id", 0, "journal chain ID")
	endpoint := flags.String("rpc", os.Getenv("EVM_RPC"), "RPC URL for repair")

	keyName := flags.String("key-env", "PRIVATE_KEY", "private-key variable name for repair")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}

	if *storeURL == "" || *chainID == 0 {
		return errors.New("journal: -store and -chain-id are required")
	}

	config, err := redis.ParseURL(*storeURL)
	if err != nil {
		return errors.New("journal: expected a redis:// or rediss:// store URL")
	}

	backend := redis.NewClient(config)
	defer func() {
		_ = backend.Close()
	}()

	store := journal.Redis(backend, *prefix, *chainID)

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if operation == "ls" {
		address, err := evmkit.ParseAddress(*sender)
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
				entry.Hash,
				entry.Nonce,
				entry.State,
			})
		}

		out := json.NewEncoder(os.Stdout)
		out.SetIndent("", "  ")

		return out.Encode(rows)
	}

	if *endpoint == "" {
		return errors.New("journal repair: -rpc is required")
	}

	signer, err := evmkit.PrivateKeyFromEnv(*keyName)
	if err != nil {
		return err
	}

	c, err := evmkit.NewFromConfig(ctx, evmkit.Config{
		RPC:     []string{*endpoint},
		ChainID: *chainID,
	}, evmkit.WithJournal(store))
	if err != nil {
		return err
	}
	defer func() {
		_ = c.Close()
	}()

	return c.WithSigner(signer).Repair(ctx)
}
