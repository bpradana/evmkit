package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/config"
	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/deployment"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/spf13/cobra"
)

func manifestPath(cfg *config.Config, name string) string {
	return cfg.Path(filepath.Join(cfg.Deployments.Directory, name+".json"))
}

func readManifest(cfg *config.Config, network string) (*deployment.Manifest, error) {
	name, n, err := cfg.Network(network)
	if err != nil {
		return nil, err
	}

	m, err := deployment.Load(manifestPath(cfg, name))
	if err != nil {
		return nil, err
	}

	if m.Network != name || m.ChainID != n.ChainID {
		return nil, evmkit.ErrWrongChain
	}

	for alias, entry := range m.Contracts {
		if _, ok := cfg.Contracts[entry.Contract]; !ok {
			return nil, fmt.Errorf("deployment %s references undefined contract %q", alias, entry.Contract)
		}
	}

	return m, nil
}

func abiFile(path string) (abi.ABI, common.Hash, error) {
	file, err := os.Open(path)
	if err != nil {
		return abi.ABI{}, common.Hash{}, err
	}
	defer func() {
		_ = file.Close()
	}()

	const limit = 4 << 20

	b, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return abi.ABI{}, common.Hash{}, err
	}

	if len(b) > limit {
		return abi.ABI{}, common.Hash{}, errors.New("ABI artifact exceeds 4 MiB")
	}

	spec, err := contract.ParseABI(bytes.NewReader(b))

	return spec, crypto.Keccak256Hash(b), err
}

type deploymentFlags struct {
	network string
	rpc     []string
	json    bool
	trace   bool
}

func newDeploymentsCommand() *cobra.Command {
	var opts deploymentFlags

	group := &cobra.Command{
		Use:   "deployments",
		Short: "Resolve and verify project contract deployments",
	}
	group.PersistentFlags().StringVar(&opts.network, "network", "", "Project network")
	group.PersistentFlags().StringSliceVar(&opts.rpc, "rpc", nil, "Override project RPC endpoints")
	group.PersistentFlags().BoolVar(&opts.json, "json", false, "Print JSON")
	group.PersistentFlags().BoolVar(&opts.trace, "trace", false, "Verify internal creations with callTracer")

	read := func(use, short string, args cobra.PositionalArgs, action func(*cobra.Command, *deployment.Manifest, []string) error) *cobra.Command {
		return &cobra.Command{
			Use:   use,
			Short: short,
			Args:  args,
			RunE: func(cmd *cobra.Command, args []string) error {
				cfg, err := readProject(cmd)
				if err != nil {
					return err
				}

				m, err := readManifest(cfg, opts.network)
				if err != nil {
					return err
				}

				return action(cmd, m, args)
			},
		}
	}
	group.AddCommand(read("list", "List deployment aliases", cobra.NoArgs, func(cmd *cobra.Command, m *deployment.Manifest, _ []string) error {
		if opts.json {
			return printJSON(cmd.OutOrStdout(), m)
		}

		for _, alias := range slices.Sorted(maps.Keys(m.Contracts)) {
			r := m.Contracts[alias]
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s  %s  %s\n", alias, r.Address.Hex(), r.Contract); err != nil {
				return err
			}
		}

		return nil
	}))
	group.AddCommand(read("show ALIAS", "Show a deployment record", cobra.ExactArgs(1), func(cmd *cobra.Command, m *deployment.Manifest, args []string) error {
		r, err := m.Resolve(args[0])
		if err != nil {
			return err
		}

		return printJSON(cmd.OutOrStdout(), r)
	}))
	group.AddCommand(read("history ALIAS", "Show previous deployments and recorded upgrades", cobra.ExactArgs(1), func(cmd *cobra.Command, m *deployment.Manifest, args []string) error {
		r, err := m.Resolve(args[0])
		if err != nil {
			return err
		}

		var upgrades []deployment.Upgrade
		if r.Proxy != nil {
			upgrades = r.Proxy.History
		}

		return printJSON(cmd.OutOrStdout(), struct {
			Replacements []deployment.Record  `json:"replacements"`
			Upgrades     []deployment.Upgrade `json:"upgrades"`
		}{
			r.History,
			upgrades,
		})
	}))

	var format string

	export := read("export", "Export the manifest or alias addresses", cobra.NoArgs, func(cmd *cobra.Command, m *deployment.Manifest, _ []string) error {
		switch format {
		case "json":
			return printJSON(cmd.OutOrStdout(), m)
		case "env":
			seen := map[string]bool{}

			var out strings.Builder

			for _, alias := range slices.Sorted(maps.Keys(m.Contracts)) {
				key := "DEPLOYMENT_" + strings.ToUpper(strings.ReplaceAll(alias, "-", "_"))
				if seen[key] {
					return errors.New("deployment aliases collide when exported as environment keys")
				}

				seen[key] = true
				fmt.Fprintf(&out, "%s=%s\n", key, m.Contracts[alias].Address.Hex())
			}

			_, err := io.WriteString(cmd.OutOrStdout(), out.String())

			return err
		default:
			return errors.New("expected --format json or env")
		}
	})
	export.Flags().StringVar(&format, "format", "json", "Export format")
	group.AddCommand(export, newDeploymentDiff(), newDeploymentVerify(&opts), newDeploymentImport(&opts))

	return group
}

func newDeploymentDiff() *cobra.Command {
	return &cobra.Command{
		Use:   "diff LEFT RIGHT",
		Short: "Compare two network manifests",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := readProject(cmd)
			if err != nil {
				return err
			}

			a, err := readManifest(cfg, args[0])
			if err != nil {
				return err
			}

			b, err := readManifest(cfg, args[1])
			if err != nil {
				return err
			}

			diffs := map[string][2]*deployment.Record{}
			for alias, rec := range a.Contracts {
				diffs[alias] = [2]*deployment.Record{&rec, nil}
			}

			for alias, rec := range b.Contracts {
				p := diffs[alias]
				if p[0] != nil && recordsEqual(*p[0], rec) {
					delete(diffs, alias)
					continue
				}

				p[1] = &rec
				diffs[alias] = p
			}

			return printJSON(cmd.OutOrStdout(), diffs)
		},
	}
}

func recordsEqual(a, b deployment.Record) bool {
	var left, right bytes.Buffer

	_ = printJSON(&left, a)
	_ = printJSON(&right, b)

	return bytes.Equal(left.Bytes(), right.Bytes())
}

func newDeploymentVerify(opts *deploymentFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "verify [ALIAS]",
		Short: "Check deployment evidence without changing the manifest",
		Args:  cobra.MaximumNArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()

			cfg, err := readProject(cmd)
			if err != nil {
				return err
			}

			m, err := readManifest(cfg, opts.network)
			if err != nil {
				return err
			}

			client, _, err := projectClient(ctx, cfg, opts.network, opts.rpc)
			if err != nil {
				return err
			}
			defer func() {
				_ = client.Close()
			}()

			if err := m.VerifyNetwork(ctx, client); err != nil {
				return err
			}

			aliases := slices.Sorted(maps.Keys(m.Contracts))
			if len(args) > 0 {
				aliases = args
			}

			observations := make(map[string]deployment.Observation)
			mismatch := false

			for _, alias := range aliases {
				rec, err := m.Resolve(alias)
				if err != nil {
					return err
				}

				_, hash, err := abiFile(cfg.Path(cfg.Contracts[rec.Contract].Input()))

				var localHash *common.Hash
				if err == nil {
					localHash = &hash
				}

				o, err := deployment.Verify(ctx, client, rec, localHash, deployment.VerifyOptions{
					Trace: opts.trace,
				})
				if err != nil {
					return fmt.Errorf("%s: %w", alias, err)
				}

				observations[alias] = o

				mismatch = mismatch || o.Mismatch()
				if !opts.json {
					if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s %s  code=%s receipt=%s proxy=%s abi=%s  block=%d\n",
						alias, o.Address.Hex(), o.Code, o.Receipt, o.Proxy, o.ABI, o.Block); err != nil {
						return err
					}
				}
			}

			if opts.json {
				if err := printJSON(cmd.OutOrStdout(), observations); err != nil {
					return err
				}
			}

			if mismatch {
				return errors.New("deployment verification found a mismatch")
			}

			return nil
		},
	}
}

func newDeploymentImport(opts *deploymentFlags) *cobra.Command {
	var (
		definition, address, txHash, foundry string
		replace                              bool
	)

	cmd := &cobra.Command{
		Use:   "import [ALIAS]",
		Short: "Register verified deployment evidence",
		Args:  cobra.MaximumNArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := readProject(cmd)
			if err != nil {
				return err
			}

			records := make(map[string]deployment.Record)

			if foundry != "" {
				if len(args) != 0 || address != "" || txHash != "" || definition != "" {
					return errors.New("--foundry cannot be combined with alias or address import flags")
				}

				file, err := os.Open(foundry)
				if err != nil {
					return err
				}

				entries, err := deployment.ReadFoundry(file)

				closeErr := file.Close()
				if err := errors.Join(err, closeErr); err != nil {
					return err
				}

				for _, e := range entries {
					records[e.Name] = deployment.Record{
						Contract:         e.Name,
						Address:          e.Address,
						Origin:           "managed",
						DeploymentTxHash: &e.Hash,
					}
				}
			} else {
				if len(args) != 1 || definition == "" || address == "" {
					return errors.New("provide an alias, --contract and --address, or --foundry")
				}

				a, err := readAddress(address)
				if err != nil {
					return err
				}

				r := deployment.Record{
					Contract: definition,
					Address:  a,
					Origin:   "external",
				}

				if txHash != "" {
					h, err := readTxHash(txHash)
					if err != nil {
						return err
					}

					r.DeploymentTxHash = &h
				}

				records[args[0]] = r
			}

			return persistDeployment(cmd, cfg, opts, records, replace)
		},
	}
	cmd.Flags().StringVar(&definition, "contract", "", "Configured contract definition")
	cmd.Flags().StringVar(&address, "address", "", "Contract address")
	cmd.Flags().StringVar(&txHash, "tx-hash", "", "Known direct creation transaction")
	cmd.Flags().StringVar(&foundry, "foundry", "", "Foundry broadcast JSON; contract names must match project definitions")
	cmd.Flags().BoolVar(&replace, "replace", false, "Authorize replacing records and retaining their prior values")

	return cmd
}

func persistDeployment(cmd *cobra.Command, cfg *config.Config, opts *deploymentFlags, records map[string]deployment.Record, replace bool) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
	defer cancel()

	client, name, err := projectClient(ctx, cfg, opts.network, opts.rpc)
	if err != nil {
		return err
	}
	defer func() {
		_ = client.Close()
	}()

	genesis, err := deployment.Genesis(ctx, client)
	if err != nil {
		return err
	}

	initial := deployment.Manifest{
		Version:     1,
		Network:     name,
		ChainID:     client.ChainID(),
		GenesisHash: &genesis,
		Contracts:   map[string]deployment.Record{},
	}

	for _, alias := range slices.Sorted(maps.Keys(records)) {
		r := records[alias]

		c, ok := cfg.Contracts[r.Contract]
		if !ok {
			return fmt.Errorf("deployment %s references undefined contract %q", alias, r.Contract)
		}

		_, hash, err := abiFile(cfg.Path(c.Input()))
		if err != nil {
			return err
		}

		r.ABIHash = &hash
		r.Artifact = c.Input()

		evidence, err := deployment.Verify(ctx, client, r, nil, deployment.VerifyOptions{
			Trace: opts.trace,
		})
		if err != nil {
			return err
		}

		if evidence.RuntimeCodeHash == nil || evidence.Mismatch() || r.DeploymentTxHash != nil && evidence.Receipt != "verified" && evidence.Receipt != "verified_trace" {
			return fmt.Errorf("deployment %s: code=%s receipt=%s; verify creation evidence or import by address", alias, evidence.Code, evidence.Receipt)
		}

		r.RuntimeCodeHash, r.DeploymentBlock, r.DeploymentBlockHash = evidence.RuntimeCodeHash, evidence.DeploymentBlock, evidence.DeploymentBlockHash
		records[alias] = r
	}

	if err := deployment.Update(manifestPath(cfg, name), initial, func(m *deployment.Manifest) error {
		for _, alias := range slices.Sorted(maps.Keys(records)) {
			if err := m.Put(alias, records[alias], replace); err != nil {
				return err
			}
		}

		return nil
	}); err != nil {
		return err
	}

	return printJSON(cmd.OutOrStdout(), records)
}
