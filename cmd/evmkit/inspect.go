package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/spf13/cobra"
)

func newDoctorCommand() *cobra.Command {
	var timeout time.Duration

	cmd := &cobra.Command{
		Use:   "doctor RPC_URL",
		Short: "Diagnose an EVM RPC endpoint",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return doctor(cmd.Context(), cmd.OutOrStdout(), args[0], timeout)
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 15*time.Second, "Timeout for the diagnostic session")

	return cmd
}

func doctor(ctx context.Context, out io.Writer, endpoint string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()

	c, err := evmkit.Dial(ctx, endpoint, evmkit.WithReadOnly(), evmkit.WithRetry(0, nil))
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
	_, err = fmt.Fprintf(out, "Chain: %s (%d)\nHead: %d\nConnect: %s\nPending blocks: %t\nTrace calls: %t\nHistorical state at %d: %t\n\nConfig\n  ChainID: %d\n  RPC: [your endpoint]\n  Mode: read_only\n",
		c.Chain().Name, c.ChainID(), head, connect, pending, debug, old, archive, c.ChainID(),
	)

	return err
}

func newTxCommand() *cobra.Command {
	var (
		endpoint string
		abiPath  string
		trace    bool
	)

	cmd := &cobra.Command{
		Use:   "tx HASH",
		Short: "Inspect an EVM transaction",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return inspectTx(cmd.Context(), cmd.OutOrStdout(), args[0], endpoint, abiPath, trace)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&endpoint, "rpc", os.Getenv("EVM_RPC"), "RPC URL")
	flags.StringVar(&abiPath, "abi", "", "ABI JSON or artifact")
	flags.BoolVar(&trace, "trace", false, "Include provider debug trace")

	return cmd
}

func inspectTx(ctx context.Context, out io.Writer, hashArg, endpoint, abiPath string, trace bool) error {
	if endpoint == "" {
		return errors.New("tx: --rpc or EVM_RPC is required")
	}

	hashBytes, err := hexutil.Decode(hashArg)
	if err != nil || len(hashBytes) != common.HashLength {
		return errors.New("expected a 32-byte transaction hash")
	}

	hash := common.BytesToHash(hashBytes)

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()

	c, err := evmkit.Dial(ctx, endpoint, evmkit.WithReadOnly())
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

	if abiPath != "" && len(tx.Data()) >= 4 {
		file, err := os.Open(abiPath)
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

	if trace {
		var trace json.RawMessage
		if err := c.RPC().CallContext(ctx, &trace, "debug_traceTransaction", hash, map[string]string{"tracer": "callTracer"}); err != nil {
			return err
		}

		result["trace"] = trace
	}

	output := json.NewEncoder(out)
	output.SetIndent("", "  ")

	return output.Encode(result)
}
