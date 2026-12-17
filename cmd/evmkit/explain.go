package main

import (
	"bytes"
	"context"
	"encoding/json"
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
	"github.com/bpradana/evmkit/explain"
	"github.com/ethereum/go-ethereum/common"
	"github.com/spf13/cobra"
)

func readTxHash(raw string) (common.Hash, error) {
	var hash common.Hash
	if err := hash.UnmarshalText([]byte(raw)); err != nil || hash == (common.Hash{}) {
		return common.Hash{}, errors.New("expected a nonzero 0x-prefixed 32-byte transaction hash")
	}

	return hash, nil
}

func newExplainCommand() *cobra.Command {
	var (
		network, path                       string
		endpoints                           []string
		outputJSON, trace, remote, metadata bool
		key, sender, storeURL               string
	)

	cmd := &cobra.Command{
		Use:   "explain [HASH]",
		Short: "Explain a transaction using receipt and ABI evidence",
		Args:  cobra.MaximumNArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			var (
				hash common.Hash
				from common.Address
				err  error
			)

			if key != "" {
				if len(args) != 0 || sender == "" {
					return errors.New("explain: --idempotency-key requires --sender and no transaction hash")
				}

				from, err = readAddress(sender)
			} else if len(args) == 1 && sender == "" && storeURL == "" {
				hash, err = readTxHash(args[0])
			} else {
				return errors.New("explain: provide a transaction hash or an idempotency key and sender")
			}

			if err != nil {
				return err
			}

			cfg, err := optionalProject(cmd)
			if err != nil {
				return err
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), time.Minute)
			defer cancel()

			if cfg != nil && network == "" && cfg.DefaultNetwork == "" && (len(endpoints) > 0 || os.Getenv("EVM_RPC") != "") {
				cfg = nil
			}

			client, name, err := projectClient(ctx, cfg, network, endpoints)
			if err != nil {
				return err
			}
			defer func() {
				_ = client.Close()
			}()

			m, err := optionalManifest(ctx, cfg, client, name)
			if err != nil {
				return err
			}

			opts := explain.Options{
				Trace:         trace,
				TokenMetadata: metadata,
			}

			if path != "" {
				spec, _, err := abiFile(path)
				if err != nil {
					return err
				}

				opts.ABI = &explain.ABI{
					Spec:   spec,
					Source: "explicit_abi",
				}
			}

			opts.ResolveABI = func(ctx context.Context, address common.Address, position *explain.Position) (*explain.ABI, error) {
				spec, err := deploymentABI(cfg, m, address, position)
				if err != nil || spec != nil || !remote {
					return spec, err
				}

				verified, err := contract.FetchVerifiedABI(ctx, client, address, contract.VerifiedABIOptions{
					EtherscanKey: os.Getenv("ETHERSCAN_API_KEY"),
				})
				if err != nil {
					return nil, err
				}

				abiSpec, err := contract.ParseABI(bytes.NewReader(verified.ABI))

				return &explain.ABI{
					Spec:      abiSpec,
					Source:    verified.Provider,
					Uncertain: position != nil,
				}, err
			}

			if key != "" {
				return explainJournal(ctx, cmd.OutOrStdout(), client, cfg, from, key, storeURL, opts, outputJSON)
			}

			r, err := explain.Explain(ctx, client, hash, opts)
			if err != nil {
				return err
			}

			if outputJSON {
				return printJSON(cmd.OutOrStdout(), r)
			}

			return printExplanation(cmd.OutOrStdout(), r)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&network, "network", "", "Project network")
	flags.StringSliceVar(&endpoints, "rpc", nil, "Override RPC endpoints")
	flags.StringVar(&path, "abi", "", "Local ABI JSON or artifact for the transaction recipient")
	flags.BoolVar(&trace, "trace", false, "Request a bounded provider call trace")
	flags.BoolVar(&remote, "remote-abi", false, "Allow explicit verified ABI discovery")
	flags.BoolVar(&metadata, "token-metadata", false, "Read current ERC-20 symbol and decimals")
	flags.StringVar(&key, "idempotency-key", "", "Explain attempts for this transaction store key")
	flags.StringVar(&sender, "sender", "", "Sender scope for an idempotency key")
	flags.StringVar(&storeURL, "store", "", "PostgreSQL or MySQL journal URL (defaults to project storage)")
	flags.BoolVar(&outputJSON, "json", false, "Print versioned JSON")

	return cmd
}

func optionalManifest(ctx context.Context, cfg *config.Config, client *evmkit.Client, name string) (*deployment.Manifest, error) {
	if cfg == nil {
		return nil, nil
	}

	m, err := readManifest(cfg, name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	return m, m.VerifyNetwork(ctx, client)
}

func deploymentABI(cfg *config.Config, manifest *deployment.Manifest, addr common.Address, position *explain.Position) (*explain.ABI, error) {
	if manifest == nil {
		return nil, nil
	}

	var (
		aliases []string
		r       deployment.Record
	)

	for _, alias := range slices.Sorted(maps.Keys(manifest.Contracts)) {
		candidate := manifest.Contracts[alias]
		if candidate.Address != addr {
			continue
		}

		if len(aliases) > 0 && candidate.Contract != r.Contract {
			return nil, errors.New("ambiguous contract definitions for address")
		}

		aliases = append(aliases, alias)
		r = candidate
	}

	if len(aliases) == 0 {
		return nil, nil
	}

	input := cfg.Contracts[r.Contract].Input()
	provenance := "deployment_artifact"
	uncertain := position != nil && (r.Proxy != nil || r.DeploymentBlock != nil && position.Block < *r.DeploymentBlock)

	expectedHash := r.ABIHash
	if position != nil && r.Proxy != nil {
		if upgrade, ok := r.Proxy.HistoricalUpgrade(position.Block, position.TransactionIndex); ok && upgrade.Artifact != "" && upgrade.ABIHash != nil {
			if !filepath.IsLocal(upgrade.Artifact) {
				return nil, errors.New("historical artifact path must be project-relative")
			}

			input, provenance, uncertain, expectedHash = upgrade.Artifact, "historical_deployment_artifact", false, upgrade.ABIHash
		}
	}

	spec, hash, err := abiFile(cfg.Path(input))
	if err != nil {
		return &explain.ABI{
			Aliases: aliases,
		}, err
	}

	if expectedHash != nil && *expectedHash != hash {
		return &explain.ABI{
			Aliases: aliases,
		}, errors.New("artifact hash differs from recorded deployment")
	}

	return &explain.ABI{
		Spec:      spec,
		Source:    provenance,
		Aliases:   aliases,
		Uncertain: uncertain,
	}, nil
}

func printExplanation(out io.Writer, r explain.Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Transaction %s on chain %d\nStatus %s\n", r.Hash.Hex(), r.ChainID, r.Status)

	if r.From != nil {
		fmt.Fprintf(&b, "From %s\n", r.From.Hex())
	}

	if r.To != nil {
		fmt.Fprintf(&b, "To %s", r.To.Hex())

		if len(r.Aliases) > 0 {
			fmt.Fprintf(&b, " (%s)", strings.Join(r.Aliases, ", "))
		}

		b.WriteByte('\n')
	}

	if r.Created != nil {
		fmt.Fprintf(&b, "Created %s\n", r.Created.Hex())
	}

	if r.Mined != nil {
		fmt.Fprintf(&b, "Block %d (%s), transaction %d\n", r.Mined.Block, r.Mined.BlockHash.Hex(), r.Mined.TransactionIndex)
	}

	if r.Kind != "" {
		fmt.Fprintf(&b, "Kind %s, value %s wei\n", r.Kind, r.Value)
	}

	if r.Call != nil && r.Call.Signature != "" {
		fmt.Fprintf(&b, "Function %s (%s)\n", r.Call.Signature, r.Call.ABI)
		writeArguments(&b, r.Call.Arguments)
	} else if len(r.Calldata) > 0 {
		fmt.Fprintf(&b, "Calldata %s\n", r.Calldata.String())
	}

	if r.Gas.Used != nil {
		fmt.Fprintf(&b, "Gas %d used of %d\n", *r.Gas.Used, r.Gas.Limit)
	}

	if r.Gas.ExecutionFee != "" {
		fmt.Fprintf(&b, "Execution fee %s wei at %s wei per gas\n", r.Gas.ExecutionFee, r.Gas.EffectivePrice)
	}

	if r.Gas.BlobFee != "" {
		fmt.Fprintf(&b, "Blob fee %s wei\n", r.Gas.BlobFee)
	}

	if r.Revert != nil {
		fmt.Fprintf(&b, "Revert %s %s (%s)\n", r.Revert.Selector, r.Revert.Signature, r.Revert.Evidence)

		if r.Revert.Reason != "" {
			fmt.Fprintf(&b, "  Reason %q\n", r.Revert.Reason)
		}

		writeArguments(&b, r.Revert.Arguments)
	}

	for _, e := range r.Events {
		if e.Signature == "" {
			fmt.Fprintf(&b, "Log %d at %s, data 0x%x, topics %v\n", e.Raw.Index, e.Raw.Address, e.Raw.Data, e.Raw.Topics)
		} else {
			fmt.Fprintf(&b, "Log %d at %s, %s\n", e.Raw.Index, e.Raw.Address, e.Signature)
			writeArguments(&b, e.Arguments)
		}
	}

	for _, m := range r.Movements {
		fmt.Fprintf(&b, "Movement %s, %s from %s to %s (%s)\n", m.Kind, m.Amount, m.From, m.To, m.Evidence)
	}

	if r.Trace != nil {
		writeTrace(&b, *r.Trace, 0)
	}

	fmt.Fprintf(&b, "Classification %s\nRetry guidance %s\n", r.Classification, r.RetryGuidance)

	if len(r.Evidence) > 0 {
		fmt.Fprintf(&b, "Evidence %s\n", strings.Join(r.Evidence, ", "))
	}

	for _, note := range r.Limitations {
		fmt.Fprintf(&b, "Limitation %s\n", note)
	}

	_, err := io.WriteString(out, b.String())

	return err
}

func writeArguments(b *strings.Builder, args []explain.Argument) {
	for _, arg := range args {
		encoded, err := json.Marshal(arg.Value)
		if err != nil {
			encoded = []byte("<unavailable>")
		}

		fmt.Fprintf(b, "  %s %s = %s\n", arg.Type, arg.Name, encoded)
	}
}

func writeTrace(b *strings.Builder, frame explain.Frame, depth int) {
	fmt.Fprintf(b, "%s%s from %s", strings.Repeat("  ", depth), frame.Type, frame.From)

	if frame.To != nil {
		fmt.Fprintf(b, " to %s", frame.To.Hex())
	}

	if frame.Call != nil && frame.Call.Signature != "" {
		fmt.Fprintf(b, " %s", frame.Call.Signature)
	}

	if frame.Error != "" {
		fmt.Fprintf(b, " error %q", frame.Error)
	}

	b.WriteByte('\n')

	for _, child := range frame.Calls {
		writeTrace(b, child, depth+1)
	}
}

func explainJournal(ctx context.Context, out io.Writer, client *evmkit.Client, cfg *config.Config, from common.Address, key, url string, opts explain.Options, jsonOutput bool) error {
	if url == "" && cfg != nil && cfg.Storage != nil {
		var err error

		url, err = cfg.Storage.ResolveDSN()
		if err != nil {
			return err
		}
	}

	journal := journalOptions{
		storeURL: url,
		chainID:  client.ChainID(),
	}

	return journal.withStore(ctx, func(ctx context.Context, store evmkit.Store) error {
		attempts, err := explain.ByKey(ctx, client, store, from, key, opts)
		if err != nil {
			return err
		}

		if jsonOutput {
			return printJSON(out, struct {
				Version  int               `json:"version"`
				Attempts []explain.Attempt `json:"attempts"`
			}{
				Version:  1,
				Attempts: attempts,
			})
		}

		for _, attempt := range attempts {
			if _, err := fmt.Fprintf(out, "Journal state %s, nonce %d\n", attempt.State, attempt.Nonce); err != nil {
				return err
			}

			if err := printExplanation(out, attempt.Result); err != nil {
				return err
			}
		}

		return nil
	})
}
