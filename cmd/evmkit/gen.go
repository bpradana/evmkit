package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/abigen"
	"github.com/spf13/cobra"
)

type genOptions struct {
	input string
	pkg   string
	name  string
	out   string
	check bool
	watch bool
	geth  bool
}

func newGenCommand() *cobra.Command {
	var opts genOptions

	cmd := &cobra.Command{
		Use:   "gen",
		Short: "Generate Go bindings from a contract ABI",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return generate(cmd.Context(), cmd.ErrOrStderr(), opts)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&opts.input, "abi", "", "ABI JSON, Foundry/Hardhat artifact, or Solidity source")
	flags.StringVar(&opts.pkg, "pkg", "", "Generated Go package")
	flags.StringVar(&opts.name, "type", "", "Go binding type name for --geth")
	flags.StringVar(&opts.out, "out", "", "Output directory (defaults to the working directory)")
	flags.BoolVar(&opts.check, "check", false, "Report stale generated code without writing")
	flags.BoolVar(&opts.watch, "watch", false, "Regenerate when the input changes")
	flags.BoolVar(&opts.geth, "geth", false, "Generate standard go-ethereum bindings")

	return cmd
}

func generate(ctx context.Context, stderr io.Writer, opts genOptions) error {
	if opts.input == "" || !token.IsIdentifier(opts.pkg) {
		return errors.New("gen requires --abi and a valid --pkg")
	}

	if opts.check && opts.watch {
		return errors.New("gen: --check and --watch are mutually exclusive")
	}

	if opts.name == "" {
		stem := strings.TrimSuffix(filepath.Base(opts.input), filepath.Ext(opts.input))
		if stem != "" {
			opts.name = strings.ToUpper(stem[:1]) + stem[1:]
		}
	}

	if opts.geth && (!token.IsIdentifier(opts.name) || !token.IsExported(opts.name)) {
		return errors.New("gen: provide an exported Go identifier with --type")
	}

	path := filepath.Join(opts.out, "bindings.go")

	var previous []byte

	once := func() error {
		src, err := os.ReadFile(opts.input)
		if err != nil {
			return err
		}

		if opts.watch && bytes.Equal(src, previous) {
			return nil
		}

		spec, bin, err := artifact(ctx, opts.input, src)
		if err != nil {
			return err
		}

		var result string
		if opts.geth {
			result, err = abigen.Bind([]string{opts.name}, []string{spec}, []string{bin}, nil, opts.pkg, nil, nil)
		} else {
			result, err = nativeBinding(opts.pkg, spec, bin)
		}

		if err != nil {
			return err
		}

		data := []byte(result)

		existing, _ := os.ReadFile(path)
		if bytes.Equal(existing, data) {
			previous = src
			return nil
		}

		if opts.check {
			return fmt.Errorf("%s is stale; run evmkit gen again", path)
		}

		if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}

		tmp, err := os.CreateTemp(filepath.Dir(path), ".evmkit-gen-*")
		if err != nil {
			return err
		}
		defer func() {
			_ = os.Remove(tmp.Name())
		}()

		_, writeErr := tmp.Write(data)

		closeErr := tmp.Close()
		if err = errors.Join(writeErr, closeErr); err != nil {
			return err
		}

		if err = os.Chmod(tmp.Name(), 0o644); err != nil {
			return err
		}

		if err = os.Rename(tmp.Name(), path); err != nil {
			return err
		}

		previous = src

		return nil
	}
	if err := once(); err != nil {
		return err
	}

	if !opts.watch {
		return nil
	}

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if err := once(); err != nil {
				_, _ = fmt.Fprintln(stderr, "evmkit gen:", err)
			}
		}
	}
}

func artifact(ctx context.Context, path string, data []byte) (string, string, error) {
	if filepath.Ext(path) == ".sol" {
		cmd := exec.CommandContext(ctx, "solc", "--combined-json", "abi,bin", path)

		raw, err := cmd.Output()
		if err != nil {
			return "", "", fmt.Errorf("run solc: %w", err)
		}

		var result struct {
			Contracts map[string]struct {
				ABI json.RawMessage
				Bin string
			}
		}
		if err = json.Unmarshal(raw, &result); err != nil {
			return "", "", err
		}

		if len(result.Contracts) != 1 {
			return "", "", errors.New("gen: use an artifact JSON file to select one contract")
		}

		for _, contract := range result.Contracts {
			return string(contract.ABI), contract.Bin, nil
		}
	}

	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		return string(data), "", nil
	}

	var result struct {
		ABI      json.RawMessage
		Bytecode json.RawMessage
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return "", "", err
	}

	if len(result.ABI) == 0 {
		return "", "", errors.New("gen: artifact does not contain an ABI")
	}

	var bin string
	if len(result.Bytecode) > 0 && json.Unmarshal(result.Bytecode, &bin) != nil {
		var object struct {
			Object string
		}
		if err := json.Unmarshal(result.Bytecode, &object); err != nil {
			return "", "", err
		}

		bin = object.Object
	}

	return string(result.ABI), strings.TrimPrefix(bin, "0x"), nil
}
