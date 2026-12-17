package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/chains"
	"github.com/bpradana/evmkit/config"
	"github.com/spf13/cobra"
)

func readProject(cmd *cobra.Command) (*config.Config, error) {
	path, err := cmd.Flags().GetString("config")
	if err != nil {
		return nil, err
	}

	return config.Load(path)
}

func optionalProject(cmd *cobra.Command) (*config.Config, error) {
	c, err := readProject(cmd)
	if errors.Is(err, os.ErrNotExist) && !cmd.Flags().Changed("config") && os.Getenv("EVMKIT_CONFIG") == "" {
		return nil, nil
	}

	return c, err
}

func projectClient(ctx context.Context, cfg *config.Config, network string, endpoints []string) (*evmkit.Client, string, error) {
	if cfg == nil {
		if network != "" {
			return nil, "", errors.New("--network requires a project configuration")
		}

		if len(endpoints) == 0 && os.Getenv("EVM_RPC") != "" {
			endpoints = []string{os.Getenv("EVM_RPC")}
		}

		if len(endpoints) == 0 {
			return nil, "", errors.New("provide --rpc or EVM_RPC, or configure a network")
		}

		client, err := evmkit.New(ctx, evmkit.WithReadOnly(), evmkit.WithRPC(endpoints...))

		return client, "", err
	}

	name, n, err := cfg.Network(network)
	if err != nil {
		return nil, "", err
	}

	peers, err := n.Endpoints(endpoints...)
	if err != nil {
		return nil, "", err
	}

	client, err := evmkit.New(ctx, evmkit.WithReadOnly(), evmkit.WithChain(chains.Lookup(n.ChainID)), evmkit.WithRPC(peers...))

	return client, name, err
}

func printJSON(out io.Writer, value any) error {
	e := json.NewEncoder(out)
	e.SetIndent("", "  ")

	return e.Encode(value)
}

func newConfigCommand() *cobra.Command {
	group := &cobra.Command{
		Use:   "config",
		Short: "Inspect optional project configuration",
	}

	var network string

	show := &cobra.Command{

		Use:   "show",
		Args:  cobra.NoArgs,
		Short: "Show project settings with RPC URLs and DSNs omitted",

		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := readProject(cmd)
			if err != nil {
				return err
			}

			if network != "" {
				name, selected, err := c.Network(network)
				if err != nil {
					return err
				}

				c.Networks = map[string]config.Network{name: selected}
				c.DefaultNetwork = name
			}

			return printJSON(cmd.OutOrStdout(), c)
		},
	}
	show.Flags().StringVar(&network, "network", "", "Show settings for this network")
	group.AddCommand(show, &cobra.Command{

		Use:   "validate",
		Args:  cobra.NoArgs,
		Short: "Validate project structure without resolving credentials",

		RunE: func(cmd *cobra.Command, _ []string) error {
			if _, err := readProject(cmd); err != nil {
				return err
			}

			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Project configuration is valid")

			return err
		},
	}, &cobra.Command{

		Use:   "schema",
		Args:  cobra.NoArgs,
		Short: "Print the project JSON Schema",

		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := io.WriteString(cmd.OutOrStdout(), config.Schema)
			return err
		},
	})

	return group
}

func generateProject(cmd *cobra.Command, args []string, opts genOptions) error {
	c, err := readProject(cmd)
	if err != nil {
		return err
	}

	names := slices.Sorted(maps.Keys(c.Contracts))
	if len(args) == 1 {
		names = args
	}

	if len(names) == 0 {
		return errors.New("gen: configure at least one contract")
	}

	if len(names) > 1 && (opts.watch || opts.out != "" || opts.pkg != "" || opts.name != "") {
		return errors.New("gen: select one contract when overriding package, output, type or watch settings")
	}

	for _, name := range names {
		binding, ok := c.Contracts[name]
		if !ok {
			return fmt.Errorf("gen: unknown contract %q", name)
		}

		single := opts
		single.input = c.Path(binding.Input())
		single.pkg = binding.Package
		single.out = c.Path(binding.Output)
		single.indexer = binding.Indexer

		for _, flag := range []string{"pkg", "out", "indexer"} {
			if !cmd.Flags().Changed(flag) {
				continue
			}

			switch flag {
			case "pkg":
				single.pkg = opts.pkg
			case "out":
				single.out = opts.out
			case "indexer":
				single.indexer = opts.indexer
			}
		}

		if err := generate(cmd.Context(), cmd.ErrOrStderr(), single); err != nil {
			return fmt.Errorf("gen %s: %w", name, err)
		}
	}

	return nil
}

func doctorProject(cmd *cobra.Command, network string, endpoints []string, timeout time.Duration, database bool) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), timeout)
	defer cancel()

	cfg, err := readProject(cmd)
	if err != nil {
		return err
	}

	if database {
		if cfg.Storage == nil {
			return errors.New("doctor: configure storage before requesting a database check")
		}

		dsn, err := cfg.Storage.ResolveDSN()
		if err != nil {
			return err
		}

		db, _, err := openJournalDatabase(dsn)
		if err != nil {
			return err
		}

		if err := errors.Join(db.PingContext(ctx), db.Close()); err != nil {
			return errors.New("doctor: database connection failed; check the configured DSN and server access")
		}

		if _, err := fmt.Fprintln(cmd.OutOrStdout(), "Database connection verified"); err != nil {
			return err
		}
	}

	for _, name := range slices.Sorted(maps.Keys(cfg.Contracts)) {
		c := cfg.Contracts[name]
		if _, _, err := abiFile(cfg.Path(c.Input())); err != nil {
			return fmt.Errorf("doctor: contract %s: %w", name, err)
		}

		opts := genOptions{
			input:   cfg.Path(c.Input()),
			pkg:     c.Package,
			out:     cfg.Path(c.Output),
			indexer: c.Indexer,
			check:   true,
		}
		if err := generate(ctx, cmd.ErrOrStderr(), opts); err != nil {
			if _, writeErr := fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s bindings: %v\n", name, err); writeErr != nil {
				return writeErr
			}
		}
	}

	client, name, err := projectClient(ctx, cfg, network, endpoints)
	if err != nil {
		return err
	}
	defer func() {
		_ = client.Close()
	}()

	head, err := client.BlockNumber(ctx)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Network %s, chain %d, head %d\n", name, client.ChainID(), head)
	if err != nil {
		return err
	}

	manifest, err := optionalManifest(ctx, cfg, client, name)
	if err != nil {
		return err
	}

	if manifest == nil {
		_, err = fmt.Fprintln(cmd.ErrOrStderr(), "Warning: no deployment manifest for this network")
		return err
	}

	return nil
}
