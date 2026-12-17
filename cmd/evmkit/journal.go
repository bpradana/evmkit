package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/journal/sql"
	"github.com/ethereum/go-ethereum/common"
	"github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq" // Register the CLI PostgreSQL driver.
	"github.com/spf13/cobra"
)

type journalOptions struct {
	storeURL string
	chainID  uint64
}

func newJournalCommand() *cobra.Command {
	var (
		opts         journalOptions
		sender       string
		listState    string
		listPlan     bool
		listEndpoint string
		endpoint     string
		keyName      string
		execute      bool
		fillGaps     bool
	)

	cmd := &cobra.Command{
		Use:   "journal",
		Short: "Inspect or repair a PostgreSQL or MySQL transaction store",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return errors.New("journal: expected ls or repair")
		},
	}
	flags := cmd.PersistentFlags()
	flags.StringVar(&opts.storeURL, "store", os.Getenv("EVM_JOURNAL"), "PostgreSQL or MySQL URL")
	flags.Uint64Var(&opts.chainID, "chain-id", 0, "Journal chain ID")

	list := &cobra.Command{
		Use:   "ls",
		Short: "List unresolved journal transactions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return listJournal(cmd.Context(), cmd.OutOrStdout(), opts, sender, listState, listPlan, listEndpoint)
		},
	}
	list.Flags().StringVar(&sender, "from", "", "Sender address")
	list.Flags().StringVar(&listState, "state", "pending", "Filter unresolved rows: pending, prepared, broadcast, send_unknown")
	list.Flags().BoolVar(&listPlan, "plan", false, "Show exact nonce gaps and a read-only repair preview command")
	list.Flags().StringVar(&listEndpoint, "rpc", os.Getenv("EVM_RPC"), "RPC URL used by --plan")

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

func (o journalOptions) withStore(ctx context.Context, action func(context.Context, evmkit.Store) error) error {
	if o.storeURL == "" || o.chainID == 0 {
		return errors.New("journal: --store and --chain-id are required")
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	db, dialect, err := openJournalDatabase(o.storeURL)
	if err != nil {
		return err
	}

	err = action(ctx, sqljournal.New(db, dialect, o.chainID))

	return errors.Join(err, db.Close())
}

func openJournalDatabase(raw string) (*sql.DB, sqljournal.Dialect, error) {
	switch {
	case strings.HasPrefix(raw, "postgresql://"), strings.HasPrefix(raw, "postgres://"):
		db, err := sql.Open("postgres", raw)
		if err != nil {
			return nil, "", errors.New("journal: invalid PostgreSQL store URL")
		}

		return db, sqljournal.PostgreSQL, nil
	case strings.HasPrefix(raw, "mysql://"):
		config, err := mysqlJournalConfig(raw)
		if err != nil {
			return nil, "", err
		}

		connector, err := mysql.NewConnector(config)
		if err != nil {
			return nil, "", errors.New("journal: invalid MySQL store configuration")
		}

		return sql.OpenDB(connector), sqljournal.MySQL, nil
	default:
		return nil, "", errors.New("journal: expected a postgres:// or mysql:// store URL")
	}
}

func mysqlJournalConfig(raw string) (*mysql.Config, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User == nil || u.User.Username() == "" || u.Fragment != "" {
		return nil, errors.New("journal: invalid MySQL store URL")
	}

	database := strings.TrimPrefix(u.Path, "/")
	if database == "" || strings.Contains(database, "/") {
		return nil, errors.New("journal: MySQL store URL requires a database name")
	}

	query, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(query) > 0 && (len(query) != 1 || len(query["tls"]) != 1) {
		return nil, errors.New("journal: MySQL store URL accepts only the tls query option")
	}

	port := u.Port()
	if port == "" {
		port = "3306"
	}

	config := mysql.NewConfig()
	config.User = u.User.Username()
	config.Passwd, _ = u.User.Password()
	config.Net = "tcp"
	config.Addr = net.JoinHostPort(u.Hostname(), port)
	config.DBName = database
	config.ParseTime = true

	config.TLSConfig = "true"
	if query.Has("tls") {
		config.TLSConfig = query.Get("tls")
		if config.TLSConfig != "true" && config.TLSConfig != "false" {
			return nil, errors.New("journal: MySQL store TLS must be true or false")
		}
	}

	return config, nil
}

func doctorStore(ctx context.Context, out io.Writer, dsn string, chainID uint64) error {
	if dsn == "" {
		return nil
	}

	db, dialect, err := openJournalDatabase(dsn)
	if err != nil {
		return err
	}
	defer func() {
		_ = db.Close()
	}()

	if err := db.PingContext(ctx); err != nil {
		return errors.New("doctor: database connection failed; check the configured DSN and server access")
	}

	version, err := sqljournal.New(db, dialect, chainID).SchemaVersion(ctx)
	if err != nil {
		return errors.New("doctor: database connected but journal schema is unavailable; run the store migration and check schema permissions")
	}

	_, err = fmt.Fprintf(out, "Database connected, journal schema v%d\n", version)

	return err
}

func listJournal(ctx context.Context, output io.Writer, opts journalOptions, sender, state string, plan bool, endpoint string) error {
	switch evmkit.EntryState(state) {
	case "pending", evmkit.EntryPrepared, evmkit.EntryBroadcast, evmkit.EntryBroadcastUnknown:
	default:
		return errors.New("journal: state must be pending, prepared, broadcast, or send_unknown")
	}

	return opts.withStore(ctx, func(ctx context.Context, store evmkit.Store) error {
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
			if state != "pending" && state != string(entry.State) {
				continue
			}

			rows = append(rows, row{
				Hash:  entry.Hash,
				Nonce: entry.Nonce,
				State: entry.State,
			})
		}

		if plan {
			if endpoint == "" {
				return errors.New("journal: --plan requires --rpc or EVM_RPC")
			}

			c, err := evmkit.NewFromConfig(ctx, evmkit.Config{
				RPC:     []string{endpoint},
				ChainID: opts.chainID,
			}, evmkit.WithStore(store))
			if err != nil {
				return err
			}

			defer func() {
				_ = c.Close()
			}()

			recovery, err := c.PlanRepair(ctx, address)
			if err != nil {
				return err
			}

			return writeJSON(output, struct {
				Attempts       []row               `json:"attempts"`
				Plan           evmkit.RecoveryPlan `json:"plan"`
				PreviewCommand string              `json:"previewCommand"`
			}{
				Attempts:       rows,
				Plan:           recovery,
				PreviewCommand: fmt.Sprintf(`evmkit journal repair --store "$EVM_JOURNAL" --rpc "$EVM_RPC" --chain-id %d --from %s`, opts.chainID, address.Hex()),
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

	return opts.withStore(ctx, func(ctx context.Context, store evmkit.Store) error {
		if endpoint == "" {
			return errors.New("journal repair: --rpc is required")
		}

		c, err := evmkit.NewFromConfig(ctx, evmkit.Config{
			RPC:     []string{endpoint},
			ChainID: opts.chainID,
		}, evmkit.WithStore(store))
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
