package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

func doctor(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)

	timeout := flags.Duration("timeout", 15*time.Second, "timeout for the diagnostic session")
	if err := flags.Parse(args); err != nil {
		return err
	}

	if flags.NArg() != 1 {
		return errors.New("usage: evmkit doctor RPC_URL")
	}

	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()

	start := time.Now()

	c, err := evmkit.Dial(ctx, flags.Arg(0), evmkit.WithReadOnly(), evmkit.WithRetry(0, nil))
	if err != nil {
		return err
	}
	defer func() {
		_ = c.Close()
	}()

	connect := time.Since(start).Round(time.Millisecond)

	head, err := c.BlockNumber(ctx)
	if err != nil {
		return err
	}

	var raw json.RawMessage

	pending := c.RPC().CallContext(ctx, &raw, "eth_getBlockByNumber", "pending", false) == nil
	debug := c.RPC().CallContext(ctx, &raw, "debug_traceCall", map[string]any{"to": common.Address{}}, "latest", map[string]string{"tracer": "callTracer"}) == nil

	var archived hexutil.Big

	old := uint64(1)
	if head > 10000 {
		old = head - 10000
	}

	archive := c.RPC().CallContext(ctx, &archived, "eth_getBalance", common.Address{}, hexutil.EncodeUint64(old)) == nil
	fmt.Printf("Chain: %s (%d)\nHead: %d\nConnect: %s\nPending blocks: %t\nTrace calls: %t\nHistorical state at %d: %t\n", c.Chain().Name, c.ChainID(), head, connect, pending, debug, old, archive)
	fmt.Printf("\nConfig\n  ChainID: %d\n  RPC: [your endpoint]\n  Mode: read_only\n", c.ChainID())

	return nil
}

func inspectTx(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("tx", flag.ContinueOnError)
	endpoint := flags.String("rpc", os.Getenv("EVM_RPC"), "RPC URL")
	abiPath := flags.String("abi", "", "ABI JSON or artifact")

	trace := flags.Bool("trace", false, "include provider debug trace")
	if err := flags.Parse(args); err != nil {
		return err
	}

	if flags.NArg() != 1 || *endpoint == "" {
		return errors.New("usage: evmkit tx -rpc RPC_URL [-abi PATH] [-trace] HASH")
	}

	hashBytes, err := hexutil.Decode(flags.Arg(0))
	if err != nil || len(hashBytes) != common.HashLength {
		return errors.New("expected a 32-byte transaction hash")
	}

	hash := common.BytesToHash(hashBytes)

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	c, err := evmkit.Dial(ctx, *endpoint, evmkit.WithReadOnly())
	if err != nil {
		return err
	}
	defer func() {
		_ = c.Close()
	}()

	info, err := c.Transaction(ctx, hash)
	if err != nil {
		return err
	}

	tx := info.Transaction

	from, err := types.Sender(types.LatestSignerForChainID(new(big.Int).SetUint64(c.ChainID())), tx)
	if err != nil {
		return err
	}

	result := map[string]any{"hash": hash, "from": from, "to": tx.To(), "nonce": tx.Nonce(), "value_wei": tx.Value().String(), "pending": info.Pending}
	if !info.Pending {
		receipt, err := c.Receipt(ctx, hash)
		if err != nil {
			return err
		}

		result["receipt"] = receipt
	}

	if *abiPath != "" && len(tx.Data()) >= 4 {
		file, err := os.Open(*abiPath)
		if err != nil {
			return err
		}
		defer func() {
			_ = file.Close()
		}()

		spec, err := contract.ParseABI(file)
		if err != nil {
			return err
		}

		method, err := spec.MethodById(tx.Data()[:4])
		if err != nil {
			return err
		}

		inputs, err := method.Inputs.Unpack(tx.Data()[4:])
		if err != nil {
			return err
		}

		result["method"], result["arguments"] = method.Sig, inputs
	}

	if *trace {
		var trace json.RawMessage
		if err := c.RPC().CallContext(ctx, &trace, "debug_traceTransaction", hash, map[string]string{"tracer": "callTracer"}); err != nil {
			return err
		}

		result["trace"] = trace
	}

	output := json.NewEncoder(os.Stdout)
	output.SetIndent("", "  ")

	return output.Encode(result)
}
