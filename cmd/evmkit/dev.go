package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/units"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/spf13/cobra"
)

type devOptions struct {
	script    string
	forkURL   string
	forkBlock uint64
	artifacts string
	bindings  string
	addresses string
	goPackage string
}

func newDevCommand() *cobra.Command {
	var options devOptions

	cmd := &cobra.Command{
		Use:   "dev --script script/Deploy.s.sol:Deploy",
		Short: "Deploy on local Anvil and regenerate bindings when artifacts change",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var block *uint64
			if cmd.Flags().Changed("fork-block") {
				block = &options.forkBlock
			}

			return runDev(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), options, block)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&options.script, "script", "", "Foundry script path with optional :ContractName")
	flags.StringVar(&options.forkURL, "fork-url", "", "Upstream RPC URL for a local fork")
	flags.Uint64Var(&options.forkBlock, "fork-block", 0, "Block at which to fork")
	flags.StringVar(&options.artifacts, "artifacts", "out", "Foundry artifact directory to watch")
	flags.StringVar(&options.bindings, "bindings", "bindings", "Generated bindings directory")
	flags.StringVar(&options.addresses, "addresses", "", "Optional output path for deployed addresses (.env or .go)")
	flags.StringVar(&options.goPackage, "address-package", "deployment", "Package for a .go address file")

	return cmd
}

func runDev(ctx context.Context, out, stderr io.Writer, opts devOptions, forkBlock *uint64) error {
	scriptPath, _, _ := strings.Cut(opts.script, ":")
	if filepath.Ext(scriptPath) != ".sol" || strings.HasPrefix(scriptPath, "-") {
		return errors.New("dev: provide --script with a Solidity script path")
	}

	if opts.addresses != "" && filepath.Ext(opts.addresses) != ".go" && filepath.Ext(opts.addresses) != ".env" {
		return errors.New("dev: --addresses must end in .env or .go")
	}

	if filepath.Ext(opts.addresses) == ".go" && (!token.IsIdentifier(opts.goPackage) || opts.goPackage == "_") {
		return errors.New("dev: invalid Go package for deployed addresses")
	}

	forge, err := exec.LookPath("forge")
	if err != nil {
		return fmt.Errorf("dev: Foundry forge is required: %w", err)
	}

	node, err := evmtest.StartAnvil(ctx, evmtest.AnvilConfig{
		ForkURL:   opts.forkURL,
		ForkBlock: forkBlock,
	})
	if err != nil {
		return err
	}
	defer func() {
		_ = node.Close()
	}()

	rpc := node.Client().Config().RPC[0]

	key, err := crypto.GenerateKey()
	if err != nil {
		return err
	}

	sender := crypto.PubkeyToAddress(key.PublicKey)
	if err := node.SetBalance(ctx, sender, units.Ether("10000")); err != nil {
		return err
	}

	broadcast, err := os.MkdirTemp("", "evmkit-dev-broadcast-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(broadcast)
	}()

	deploy := exec.CommandContext(ctx, forge, "script", opts.script,
		"--rpc-url", rpc, "--broadcast", "--private-key", fmt.Sprintf("%x", crypto.FromECDSA(key)))

	deploy.Env = append(os.Environ(), "FOUNDRY_BROADCAST="+broadcast)
	deploy.Stdout, deploy.Stderr = stderr, stderr

	if err := deploy.Run(); err != nil {
		return fmt.Errorf("dev: forge script: %w", err)
	}

	latest := filepath.Join(broadcast, filepath.Base(scriptPath), strconv.FormatUint(node.Client().ChainID(), 10), "run-latest.json")

	records, err := os.ReadFile(latest)
	if err != nil {
		return fmt.Errorf("dev: read Foundry broadcast: %w", err)
	}

	addresses, err := deploymentAddresses(records)
	if err != nil {
		return err
	}

	if _, err := fmt.Fprintf(out, "EVM_RPC=%s\n%s", rpc, renderAddressEnv(addresses)); err != nil {
		return err
	}

	if opts.addresses != "" {
		data, err := addressFile(opts, rpc, addresses)
		if err != nil {
			return err
		}

		if err := writeBindingOutput(opts.addresses, data); err != nil {
			return err
		}
	}

	return watchArtifacts(ctx, stderr, opts.artifacts, opts.bindings)
}

type deploymentAddress struct {
	name    string
	address common.Address
}

func deploymentAddresses(raw []byte) ([]deploymentAddress, error) {
	var broadcast struct {
		Transactions []struct {
			Type    string         `json:"transactionType"`
			Name    string         `json:"contractName"`
			Address common.Address `json:"contractAddress"`
		}
	}

	if err := json.Unmarshal(raw, &broadcast); err != nil {
		return nil, err
	}

	var records []deploymentAddress

	used := make(map[string]bool)

	for _, tx := range broadcast.Transactions {
		if (tx.Type != "CREATE" && tx.Type != "CREATE2") || tx.Address == (common.Address{}) {
			continue
		}

		name := strings.ToUpper(tx.Name)
		if !token.IsIdentifier(name) || name == "_" {
			name = "CONTRACT"
		}

		base := name
		for suffix := 2; used[name]; suffix++ {
			name = base + "_" + strconv.Itoa(suffix)
		}

		used[name] = true
		records = append(records, deploymentAddress{
			name:    name,
			address: tx.Address,
		})
	}

	if len(records) == 0 {
		return nil, errors.New("dev: Foundry broadcast contains no created contracts")
	}

	return records, nil
}

func renderAddressEnv(addresses []deploymentAddress) string {
	var out strings.Builder

	for _, record := range addresses {
		fmt.Fprintf(&out, "EVMKIT_%s=%s\n", record.name, record.address.Hex())
	}

	return out.String()
}

func addressFile(options devOptions, rpc string, addresses []deploymentAddress) ([]byte, error) {
	if filepath.Ext(options.addresses) == ".env" {
		return []byte("EVM_RPC=" + rpc + "\n" + renderAddressEnv(addresses)), nil
	}

	var source strings.Builder

	fmt.Fprintf(&source, "// Code generated by evmkit dev. DO NOT EDIT.\n\npackage %s\n\nconst RPC = %q\n", options.goPackage, rpc)

	for _, record := range addresses {
		fmt.Fprintf(&source, "const Address_%s = %q\n", record.name, record.address.Hex())
	}

	return format.Source([]byte(source.String()))
}

func watchArtifacts(ctx context.Context, stderr io.Writer, artifacts, bindings string) error {
	var previous [sha256.Size]byte

	check := func() error {
		current, err := artifactDigest(artifacts)
		if err != nil {
			return err
		}

		if current == previous {
			return nil
		}

		if err := generateDirectory(ctx, stderr, genOptions{
			dir: artifacts,
			out: bindings,
		}); err != nil {
			return err
		}

		previous = current

		return nil
	}
	if err := check(); err != nil {
		return err
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := check(); err != nil {
				_, _ = fmt.Fprintln(stderr, "dev: regenerate:", err)
			}
		}
	}
}

func artifactDigest(root string) ([sha256.Size]byte, error) {
	hash := sha256.New()

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !entry.Type().IsRegular() || filepath.Ext(path) != ".json" {
			return nil
		}

		info, err := entry.Info()
		if err != nil {
			return err
		}

		_, err = fmt.Fprintf(hash, "%q %d %d\n", path, info.Size(), info.ModTime().UnixNano())

		return err
	})
	if err != nil {
		return [sha256.Size]byte{}, err
	}

	return [sha256.Size]byte(hash.Sum(nil)), nil
}
