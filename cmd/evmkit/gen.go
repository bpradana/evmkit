package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/abigen"
)

func generate(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("gen", flag.ContinueOnError)
	input := flags.String("abi", "", "ABI JSON, Foundry/Hardhat artifact, or Solidity source")
	pkg := flags.String("pkg", "", "generated Go package")
	name := flags.String("type", "", "Go binding type name")
	out := flags.String("out", "", "output directory (defaults to the working directory)")
	check := flags.Bool("check", false, "report stale generated code without writing")
	watch := flags.Bool("watch", false, "regenerate when the input changes")

	geth := flags.Bool("geth", false, "generate standard go-ethereum bindings instead")
	if err := flags.Parse(args); err != nil {
		return err
	}

	if *input == "" || !token.IsIdentifier(*pkg) {
		return errors.New("gen requires -abi and a valid -pkg")
	}

	if *check && *watch {
		return errors.New("gen: -check and -watch are mutually exclusive")
	}

	if *name == "" {
		stem := strings.TrimSuffix(filepath.Base(*input), filepath.Ext(*input))
		if stem != "" {
			*name = strings.ToUpper(stem[:1]) + stem[1:]
		}
	}

	if *geth && (!token.IsIdentifier(*name) || !token.IsExported(*name)) {
		return errors.New("gen: provide an exported Go identifier with -type")
	}

	path := filepath.Join(*out, "bindings.go")

	var previous []byte

	once := func() error {
		src, err := os.ReadFile(*input)
		if err != nil {
			return err
		}

		if *watch && bytes.Equal(src, previous) {
			return nil
		}

		spec, bin, err := artifact(ctx, *input, src)
		if err != nil {
			return err
		}

		var result string
		if *geth {
			result, err = abigen.Bind([]string{*name}, []string{spec}, []string{bin}, nil, *pkg, nil, nil)
		} else {
			result, err = nativeBinding(*pkg, spec, bin)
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

		if *check {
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

	if !*watch {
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
				fmt.Fprintln(os.Stderr, "evmkit gen:", err)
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
