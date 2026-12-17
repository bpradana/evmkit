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
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/spf13/cobra"
)

func newDoctorCommand() *cobra.Command {
	var (
		timeout   time.Duration
		network   string
		endpoints []string
		database  bool
		storeURL  string
	)

	cmd := &cobra.Command{
		Use:   "doctor [RPC_URL]",
		Short: "Diagnose an EVM RPC endpoint",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return doctorProject(cmd, network, endpoints, timeout, database, storeURL)
			}

			if network != "" || len(endpoints) != 0 || database {
				return errors.New("doctor: positional RPC cannot be combined with project flags")
			}

			return doctor(cmd.Context(), cmd.OutOrStdout(), args[0], timeout, storeURL)
		},
	}
	cmd.Flags().DurationVar(&timeout, "timeout", 15*time.Second, "Timeout for the diagnostic session")
	cmd.Flags().StringVar(&network, "network", "", "Project network")
	cmd.Flags().StringSliceVar(&endpoints, "rpc", nil, "Override project RPC endpoints")
	cmd.Flags().BoolVar(&database, "database", false, "Check configured store connectivity and schema")
	cmd.Flags().StringVar(&storeURL, "store", "", "PostgreSQL or MySQL store URL for schema checks")

	return cmd
}

func doctor(ctx context.Context, out io.Writer, endpoint string, timeout time.Duration, storeURL string) error {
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

	if err := doctorRPC(ctx, out, c, time.Since(start).Round(time.Millisecond)); err != nil {
		return err
	}

	return doctorStore(ctx, out, storeURL, c.ChainID())
}

func doctorRPC(ctx context.Context, out io.Writer, c *evmkit.Client, connect time.Duration) error {
	head, err := c.BlockNumber(ctx)
	if err != nil {
		return err
	}

	var raw json.RawMessage

	probeBlock := func(tag string) bool {
		var block json.RawMessage

		return c.RPC().CallContext(ctx, &block, "eth_getBlockByNumber", tag, false) == nil &&
			len(block) != 0 && string(block) != "null"
	}
	pending, safe, finalized := probeBlock("pending"), probeBlock("safe"), probeBlock("finalized")
	debug := c.RPC().CallContext(ctx, &raw, "debug_traceCall", map[string]any{"to": common.Address{}}, "latest", map[string]string{"tracer": "callTracer"}) == nil

	var archived hexutil.Big

	old := uint64(1)
	if head > 10000 {
		old = head - 10000
	}

	archive := c.RPC().CallContext(ctx, &archived, "eth_getBalance", common.Address{}, hexutil.EncodeUint64(old)) == nil
	_, err = fmt.Fprintf(out, "Chain: %s (%d)\nHead: %d\nConnect: %s\nPending blocks: %t\nSafe blocks: %t\nFinalized blocks: %t\nTrace calls: %t\nHistorical state at %d: %t\n\nConfig\n  ChainID: %d\n  RPC: [your endpoint]\n  Mode: read_only\n",
		c.Chain().Name, c.ChainID(), head, connect, pending, safe, finalized, debug, old, archive, c.ChainID(),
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

	var spec abi.ABI
	if abiPath != "" {
		spec, err = readABI(abiPath)
		if err != nil {
			return err
		}

		addCallDetails(result, tx.Data(), spec)
	}

	if trace {
		var trace traceFrame
		if err := c.RPC().CallContext(ctx, &trace, "debug_traceTransaction", hash, map[string]string{"tracer": "callTracer"}); err != nil {
			return err
		}

		trace.annotate(tx.To(), spec)
		result["trace"] = trace
	}

	output := json.NewEncoder(out)
	output.SetIndent("", "  ")

	return output.Encode(result)
}

// traceFrame models the nested callTracer response.
type traceFrame struct {
	Type         string          `json:"type"`
	From         common.Address  `json:"from"`
	To           *common.Address `json:"to,omitempty"`
	Input        hexutil.Bytes   `json:"input"`
	Output       hexutil.Bytes   `json:"output,omitempty"`
	Gas          hexutil.Uint64  `json:"gas"`
	GasUsed      hexutil.Uint64  `json:"gasUsed"`
	Value        *hexutil.Big    `json:"value,omitempty"`
	Error        string          `json:"error,omitempty"`
	RevertReason string          `json:"revertReason,omitempty"`
	Method       string          `json:"method,omitempty"`
	Arguments    []any           `json:"arguments,omitempty"`
	Calls        []traceFrame    `json:"calls,omitempty"`
}

func (f *traceFrame) annotate(target *common.Address, spec abi.ABI) {
	if f.To != nil && target != nil && *f.To == *target {
		f.Method, f.Arguments = callDetails(f.Input, spec)
	}

	if f.Error != "" && f.RevertReason == "" {
		f.RevertReason, _ = abi.UnpackRevert(f.Output)
	}

	for i := range f.Calls {
		f.Calls[i].annotate(target, spec)
	}
}

func addCallDetails(result map[string]any, input []byte, spec abi.ABI) {
	if method, arguments := callDetails(input, spec); method != "" {
		result["method"] = method
		result["arguments"] = arguments
	}
}

func callDetails(input []byte, spec abi.ABI) (string, []any) {
	if len(input) < 4 {
		return "", nil
	}

	method, err := spec.MethodById(input[:4])
	if err != nil {
		return "", nil
	}

	values, _ := method.Inputs.Unpack(input[4:])

	return method.Sig, values
}
