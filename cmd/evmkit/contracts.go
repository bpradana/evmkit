package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/bpradana/evmkit/contract"
	"github.com/bpradana/evmkit/deployment"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/spf13/cobra"
)

func newContractsCommand() *cobra.Command {
	group := &cobra.Command{
		Use:   "contracts",
		Short: "Import existing contracts and cache verified ABIs",
	}

	var (
		opts                               deploymentFlags
		definition, addr                   string
		discover, generateBinding, replace bool
	)

	cmd := &cobra.Command{
		Use:   "import ALIAS",
		Short: "Register an existing contract with a local or explicitly fetched ABI",
		Args:  cobra.ExactArgs(1),

		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := readProject(cmd)
			if err != nil {
				return err
			}

			if definition == "" {
				definition = args[0]
			}

			model, ok := cfg.Contracts[definition]
			if !ok {
				return errors.New("add the contract definition and ABI path to evmkit.yaml before importing")
			}

			address, err := readAddress(addr)
			if err != nil {
				return err
			}

			record := deployment.Record{
				Contract: definition,
				Address:  address,
				Origin:   "external",
			}

			if discover {
				if model.ABI == "" {
					return errors.New("--fetch-abi requires a local abi path rather than a compiler artifact")
				}

				ctx, cancel := context.WithTimeout(cmd.Context(), 40*time.Second)
				defer cancel()

				client, _, err := projectClient(ctx, cfg, opts.network, opts.rpc)
				if err != nil {
					return err
				}
				defer func() {
					_ = client.Close()
				}()

				verified, err := contract.FetchVerifiedABI(ctx, client, address, contract.VerifiedABIOptions{
					EtherscanKey: os.Getenv("ETHERSCAN_API_KEY"),
				})
				if err != nil {
					return err
				}

				record.ABIProvider = verified.Provider

				path := cfg.Path(model.ABI)
				if err := cacheABI(path, verified.ABI); err != nil {
					return err
				}

				if verified.Implementation != address {
					record.Proxy = &deployment.Proxy{
						Kind:           "detected",
						Implementation: verified.Implementation,
					}
				}

				if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "Cached %s ABI for %s at %s (Keccak-256 %s)\n",
					verified.Provider, verified.Implementation.Hex(), path, crypto.Keccak256Hash(verified.ABI).Hex()); err != nil {
					return err
				}
			}

			if err := persistDeployment(cmd, cfg, &opts, map[string]deployment.Record{args[0]: record}, replace); err != nil {
				return err
			}

			if generateBinding {
				return generateProject(cmd, []string{definition}, genOptions{})
			}

			return nil
		},
	}
	cmd.Flags().StringVar(&opts.network, "network", "", "Project network")
	cmd.Flags().StringSliceVar(&opts.rpc, "rpc", nil, "Override project RPC endpoints")
	cmd.Flags().StringVar(&definition, "contract", "", "Configured contract definition (defaults to alias)")
	cmd.Flags().StringVar(&addr, "address", "", "Deployed contract address")
	cmd.Flags().BoolVar(&discover, "fetch-abi", false, "Fetch a verified ABI to an unused local path")
	cmd.Flags().BoolVar(&generateBinding, "generate", false, "Generate bindings after registration")
	cmd.Flags().BoolVar(&replace, "replace", false, "Authorize replacing the prior deployment record")
	group.AddCommand(cmd)

	return group
}

func cacheABI(path string, data json.RawMessage) error {
	if len(data) > 4<<20 {
		return errors.New("verified ABI exceeds 4 MiB")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".evmkit-abi-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.Remove(tmp.Name())
	}()

	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Sync(), tmp.Close()); err != nil {
		return err
	}
	// Link publishes a complete file without overwriting a concurrently created ABI.
	return os.Link(tmp.Name(), path)
}
