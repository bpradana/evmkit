package main

import (
	"errors"
	"fmt"
	"math/big"
	"os"
	"strings"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/indexer"
	"github.com/bpradana/evmkit/journal/sql"
	"github.com/spf13/cobra"
)

func newIndexerCommand() *cobra.Command {
	var (
		name, endpoint, database, finality string
		confirmations                      uint64
	)

	root := &cobra.Command{
		Use:   "indexer",
		Short: "Inspect a PostgreSQL or MySQL indexer checkpoint",
	}
	flags := root.PersistentFlags()
	flags.StringVar(&name, "name", "", "Indexer identity")
	flags.StringVar(&endpoint, "rpc", os.Getenv("EVM_RPC"), "EVM RPC endpoint")
	flags.StringVar(&database, "store", os.Getenv("EVM_INDEXER_STORE"), "PostgreSQL or MySQL connection URL")
	flags.StringVar(&finality, "finality", "finalized", "Eligible head policy (finalized, safe, confirmations, optimistic)")
	flags.Uint64Var(&confirmations, "confirmations", 0, "Descendant depth for confirmation mode")

	for _, action := range []struct {
		name        string
		description string
		verify      bool
	}{
		{
			name:        "status",
			description: "Show indexing progress as JSON",
		},
		{
			name:        "checkpoints",
			description: "Show the committed indexer checkpoint as JSON",
		},
		{
			name:        "sources",
			description: "Show registered source configuration as JSON",
		},
		{
			name:        "failures",
			description: "Show the last recorded processing failure",
		},
		{
			name:        "verify",
			description: "Verify the committed checkpoint against the canonical chain",
			verify:      true,
		},
		{
			name:        "doctor",
			description: "Check RPC finality, PostgreSQL metadata, and checkpoint canonicality",
			verify:      true,
		},
	} {
		root.AddCommand(&cobra.Command{
			Use:   action.name,
			Short: action.description,
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if name == "" || endpoint == "" || (!strings.HasPrefix(database, "postgres://") &&
					!strings.HasPrefix(database, "postgresql://") && !strings.HasPrefix(database, "mysql://")) {
					return errors.New("indexer: --name, --rpc and a PostgreSQL or MySQL --store URL are required")
				}

				policy, err := indexerFinality(finality, confirmations)
				if err != nil {
					return err
				}

				db, sqlDialect, err := openJournalDatabase(database)
				if err != nil {
					return err
				}
				defer func() {
					_ = db.Close()
				}()

				client, err := evmkit.Dial(cmd.Context(), endpoint, evmkit.WithReadOnly())
				if err != nil {
					return err
				}
				defer func() {
					_ = client.Close()
				}()

				dialect := indexer.PostgreSQL
				if sqlDialect == sqljournal.MySQL {
					dialect = indexer.MySQL
				}

				idx, err := indexer.New(client, db, indexer.Config{
					Name:     name,
					Dialect:  dialect,
					Finality: policy,
				})
				if err != nil {
					return err
				}

				status, err := idx.Status(cmd.Context())
				if err != nil {
					return err
				}

				if action.verify && status.Checkpoint != nil {
					header, err := client.HeaderByNumber(cmd.Context(), new(big.Int).SetUint64(status.Checkpoint.Number))
					if err != nil {
						return err
					}

					if header.Hash() != status.Checkpoint.Hash {
						return fmt.Errorf("%w: checkpoint block %d", indexer.ErrCanonical, status.Checkpoint.Number)
					}
				}

				if action.name == "checkpoints" {
					return writeJSON(cmd.OutOrStdout(), status.Checkpoint)
				}

				if action.name == "sources" {
					return writeJSON(cmd.OutOrStdout(), status.Sources)
				}

				if action.name == "failures" {
					return writeJSON(cmd.OutOrStdout(), status.LastFailure)
				}

				return writeJSON(cmd.OutOrStdout(), status)
			},
		})
	}

	return root
}

func indexerFinality(name string, depth uint64) (indexer.Finality, error) {
	if depth != 0 && name != "confirmations" {
		return indexer.Finality{}, errors.New("indexer: --confirmations requires --finality confirmations")
	}

	switch name {
	case "finalized":
		return indexer.Finalized, nil
	case "safe":
		return indexer.Safe, nil
	case "optimistic":
		return indexer.Optimistic(1), nil
	case "confirmations":
		if depth != 0 {
			return indexer.Confirmations(depth), nil
		}
	}

	return indexer.Finality{}, errors.New("indexer: select finalized, safe, optimistic, or confirmations with a positive depth")
}
