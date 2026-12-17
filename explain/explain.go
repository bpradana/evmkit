// Package explain provides read-only, ABI-driven diagnostics for EVM transactions and simulations.
package explain

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

// ABI describes the provenance of a decoding interface.
type ABI struct {
	Spec      abi.ABI
	Source    string
	Aliases   []string
	Uncertain bool
}

// Position identifies mined execution for historical ABI selection.
type Position struct {
	Block            uint64      `json:"block"`
	BlockHash        common.Hash `json:"blockHash"`
	TransactionIndex uint        `json:"transactionIndex"`
}

// Options controls one explanation. ResolveABI may return a nil ABI for unknown addresses.
type Options struct {
	ABI           *ABI
	ResolveABI    func(context.Context, common.Address, *Position) (*ABI, error)
	Trace         bool
	TokenMetadata bool
}

// Result is the versioned machine-readable explanation.
type Result struct {
	Version         int             `json:"version"`
	ChainID         uint64          `json:"chainId"`
	Hash            *common.Hash    `json:"hash,omitempty"`
	Type            *uint8          `json:"type,omitempty"`
	Status          string          `json:"status"`
	Classification  string          `json:"classification"`
	RetryGuidance   string          `json:"retryGuidance"`
	From            *common.Address `json:"from,omitempty"`
	To              *common.Address `json:"to,omitempty"`
	Nonce           *uint64         `json:"nonce,omitempty"`
	Value           string          `json:"valueWei,omitempty"`
	Kind            string          `json:"kind,omitempty"`
	Created         *common.Address `json:"created,omitempty"`
	Calldata        hexutil.Bytes   `json:"calldata,omitempty"`
	Call            *Call           `json:"call,omitempty"`
	Aliases         []string        `json:"aliases,omitempty"`
	Mined           *Position       `json:"mined,omitempty"`
	Gas             Gas             `json:"gas"`
	Events          []Event         `json:"events,omitempty"`
	Movements       []Movement      `json:"movements,omitempty"`
	Revert          *Revert         `json:"revert,omitempty"`
	Trace           *Frame          `json:"trace,omitempty"`
	Evidence        []string        `json:"evidence,omitempty"`
	Limitations     []string        `json:"limitations,omitempty"`
	SimulationBlock evmkit.BlockRef `json:"simulationBlock,omitempty"`
	ReturnData      hexutil.Bytes   `json:"returnData,omitempty"`
}

// Gas separates transaction limits, observed receipt fees and simulation estimates.
type Gas struct {
	Limit          uint64  `json:"limit,omitempty"`
	Used           *uint64 `json:"used,omitempty"`
	Estimate       *uint64 `json:"estimate,omitempty"`
	EffectivePrice string  `json:"effectivePriceWei,omitempty"`
	ExecutionFee   string  `json:"executionFeeWei,omitempty"`
	GasPrice       string  `json:"gasPriceWei,omitempty"`
	FeeCap         string  `json:"feeCapWei,omitempty"`
	TipCap         string  `json:"tipCapWei,omitempty"`
	BlobGasUsed    uint64  `json:"blobGasUsed,omitempty"`
	BlobFeeCap     string  `json:"blobFeeCapWei,omitempty"`
	BlobFee        string  `json:"blobFeeWei,omitempty"`
	FeeComplete    bool    `json:"feeComplete"`
}

// Call identifies a known ABI signature and its arguments, or a raw selector.
type Call struct {
	Selector  string     `json:"selector,omitempty"`
	Signature string     `json:"signature,omitempty"`
	Arguments []Argument `json:"arguments,omitempty"`
	ABI       string     `json:"abi,omitempty"`
	Uncertain bool       `json:"uncertain,omitempty"`
}

// Argument contains an ABI value in lossless JSON form. Integers are decimal strings.
type Argument struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	Value     any    `json:"value"`
	TopicHash bool   `json:"topicHash,omitempty"`
}

// Event retains the provider's raw receipt log alongside any ABI interpretation.
type Event struct {
	Raw       types.Log  `json:"raw"`
	Signature string     `json:"signature,omitempty"`
	Arguments []Argument `json:"arguments,omitempty"`
	ABI       string     `json:"abi,omitempty"`
	Uncertain bool       `json:"uncertain,omitempty"`
}

// Movement describes value observed in the transaction or an emitted token event.
type Movement struct {
	Kind            string          `json:"kind"`
	Evidence        string          `json:"evidence"`
	Token           *common.Address `json:"token,omitempty"`
	From            common.Address  `json:"from"`
	To              common.Address  `json:"to"`
	Amount          string          `json:"rawAmount"`
	TokenID         string          `json:"tokenId,omitempty"`
	Metadata        *AssetMetadata  `json:"metadata,omitempty"`
	FormattedAmount string          `json:"formattedAmount,omitempty"`
	LogIndex        *uint           `json:"logIndex,omitempty"`
}

// AssetMetadata describes a bounded optional ERC-20 metadata read.
type AssetMetadata struct {
	Symbol   string `json:"symbol,omitempty"`
	Decimals *uint8 `json:"decimals,omitempty"`
	Source   string `json:"source"`
}

// Revert retains raw bytes, decoding provenance and any known Solidity diagnostics.
type Revert struct {
	Data      hexutil.Bytes `json:"data"`
	Evidence  string        `json:"evidence"`
	Selector  string        `json:"selector,omitempty"`
	Signature string        `json:"signature,omitempty"`
	Reason    string        `json:"reason,omitempty"`
	Arguments []Argument    `json:"arguments,omitempty"`
	Uncertain bool          `json:"uncertain,omitempty"`
}

// Explain reads a transaction and its receipt. Missing provider data can yield a partial result.
func Explain(ctx context.Context, client *evmkit.Client, hash common.Hash, opts Options) (Result, error) {
	if client == nil || hash == (common.Hash{}) {
		return Result{}, errors.New("explain: client and nonzero transaction hash required")
	}

	r := Result{
		Version:        1,
		ChainID:        client.ChainID(),
		Hash:           &hash,
		Status:         "not_observed",
		Classification: "not_observed",
		RetryGuidance:  "reconcile_existing_transaction",
	}

	info, err := client.Transaction(ctx, hash)
	if errors.Is(err, evmkit.ErrNotFound) && ctx.Err() == nil {
		r.note("Selected RPC did not observe this transaction. Other providers may have seen it.")
		return r, nil
	}

	if err != nil {
		return r, contextError(ctx, err)
	}

	tx := info.Transaction
	if tx == nil || tx.Hash() != hash || tx.Protected() && !tx.ChainId().IsUint64() ||
		tx.Protected() && tx.ChainId().Uint64() != client.ChainID() {
		return r, evmkit.ErrInvalidRPCResponse
	}

	from, err := types.Sender(types.LatestSignerForChainID(new(big.Int).SetUint64(client.ChainID())), tx)
	if err != nil {
		return r, err
	}

	r.From, r.To, r.Value, r.Calldata = &from, tx.To(), tx.Value().String(), tx.Data()
	nonce, kind := tx.Nonce(), tx.Type()
	r.Nonce, r.Type = &nonce, &kind

	r.Gas.Limit = tx.Gas()
	if kind == types.LegacyTxType || kind == types.AccessListTxType {
		r.Gas.GasPrice = tx.GasPrice().String()
	} else {
		r.Gas.FeeCap, r.Gas.TipCap = tx.GasFeeCap().String(), tx.GasTipCap().String()
	}

	if kind == types.BlobTxType {
		r.Gas.BlobFeeCap = tx.BlobGasFeeCap().String()
	}

	r.Evidence = append(r.Evidence, "signed_transaction")
	r.Status, r.Classification = "pending", "pending"

	var receipt *types.Receipt
	if !info.Pending {
		receipt, err = client.Receipt(ctx, hash)
		if err != nil && !errors.Is(err, evmkit.ErrNotFound) {
			return r, contextError(ctx, err)
		}

		if receipt == nil {
			r.Status, r.Classification = "receipt_unavailable", "insufficient_evidence"
		} else if err := r.applyReceipt(ctx, client, receipt); err != nil {
			return r, contextError(ctx, err)
		}
	}

	target := opts.ABI
	cache := map[common.Address]*ABI{}

	if r.To != nil {
		if target == nil {
			target = r.resolve(ctx, opts, *r.To)
		}

		cache[*r.To] = target
	}

	r.describeCall(target)

	if receipt != nil && r.Mined != nil {
		r.describeEvents(ctx, opts, receipt.Logs, cache)

		if opts.TokenMetadata {
			r.describeTokenMetadata(ctx, client)
		}
	}

	if opts.Trace {
		if r.Mined == nil {
			r.note("Execution trace requires a canonical mined receipt.")
		} else {
			r.describeTrace(ctx, client, opts, cache)
		}
	}

	if r.Status == "reverted" && r.Revert == nil {
		r.note("The receipt indicates failure and provides no revert data.")
	}

	if (r.Status == "succeeded" || r.Status == "reverted") && !r.Gas.FeeComplete {
		r.note("Reported fees may omit chain-specific charges such as rollup L1 data fees.")
	}

	if err := ctx.Err(); err != nil {
		return r, err
	}

	return r, nil
}

func (r *Result) applyReceipt(ctx context.Context, client *evmkit.Client, rec *types.Receipt) error {
	if rec.TxHash != *r.Hash || rec.BlockNumber == nil || !rec.BlockNumber.IsUint64() ||
		rec.BlockHash == (common.Hash{}) || rec.Status > types.ReceiptStatusSuccessful {
		return evmkit.ErrInvalidRPCResponse
	}

	h, err := client.HeaderByNumber(ctx, rec.BlockNumber)
	if err != nil && !errors.Is(err, evmkit.ErrNotFound) {
		return err
	}

	if h == nil || h.Number == nil || h.Number.Cmp(rec.BlockNumber) != 0 || h.Hash() != rec.BlockHash {
		r.Status, r.Classification = "noncanonical_receipt", "canonical_mismatch"
		r.note("Selected RPC returned a receipt that could not be matched to its canonical block.")

		return nil
	}

	r.Evidence = append(r.Evidence, "canonical_receipt")
	r.Mined = &Position{
		Block:            rec.BlockNumber.Uint64(),
		BlockHash:        rec.BlockHash,
		TransactionIndex: rec.TransactionIndex,
	}

	r.Gas.Used = &rec.GasUsed
	if rec.EffectiveGasPrice != nil {
		r.Gas.EffectivePrice = rec.EffectiveGasPrice.String()
		r.Gas.ExecutionFee = fee(rec.GasUsed, rec.EffectiveGasPrice)
	}

	r.Gas.BlobGasUsed = rec.BlobGasUsed
	if rec.BlobGasPrice != nil {
		r.Gas.BlobFee = fee(rec.BlobGasUsed, rec.BlobGasPrice)
	}

	r.Gas.FeeComplete = r.ChainID == 1 && r.Gas.ExecutionFee != "" && (*r.Type != types.BlobTxType || r.Gas.BlobFee != "")

	r.Status, r.Classification, r.RetryGuidance = "reverted", "unknown_execution_failure", "insufficient_evidence"
	if len(rec.PostState) != 0 {
		r.Status, r.Classification, r.RetryGuidance = "mined_status_unknown", "pre_status_receipt", "reconcile_existing_transaction"
		r.note("This receipt predates the execution status field.")

		return nil
	}

	if rec.Status == types.ReceiptStatusSuccessful {
		r.Status, r.Classification, r.RetryGuidance = "succeeded", "successful_execution", "no_retry_needed"
		if r.To == nil && rec.ContractAddress != (common.Address{}) {
			r.Created = &rec.ContractAddress
		}
	}

	if r.From != nil && r.Value != "0" {
		to := r.To
		if to == nil {
			to = r.Created
		}

		if to != nil {
			evidence := "attempted_transaction_value"
			if r.Status == "succeeded" {
				evidence = "successful_transaction_value"
			}

			r.Movements = append(r.Movements, Movement{
				Kind:     "native",
				Evidence: evidence,
				From:     *r.From,
				To:       *to,
				Amount:   r.Value,
			})
		}
	}

	return nil
}

func fee(gas uint64, price *big.Int) string {
	return new(big.Int).Mul(new(big.Int).SetUint64(gas), price).String()
}

func (r *Result) resolve(ctx context.Context, opts Options, addr common.Address) *ABI {
	if opts.ResolveABI == nil {
		return nil
	}

	spec, err := opts.ResolveABI(ctx, addr, r.Mined)
	if err != nil {
		r.note(fmt.Sprintf("ABI unavailable for %s.", addr))
	}

	return spec
}

func (r *Result) note(message string) {
	if !slices.Contains(r.Limitations, message) && len(r.Limitations) < 64 {
		r.Limitations = append(r.Limitations, message)
	}
}

func (r *Result) describeCall(spec *ABI) {
	switch {
	case r.To == nil:
		r.Kind = "creation"
		r.note("Contract creation input contains initcode and cannot be split into constructor arguments without a matching artifact.")
	case len(r.Calldata) == 0:
		r.Kind = "empty_calldata"
		r.note("Empty calldata can invoke receive or fallback code when the recipient is a contract.")
	case len(r.Calldata) < 4:
		r.Kind = "short_calldata"
	default:
		r.Kind = "call"
	}

	if spec != nil {
		r.Aliases = slices.Clone(spec.Aliases)
	}

	if r.To == nil || len(r.Calldata) < 4 {
		return
	}

	r.Call = decodeCall(r.Calldata, spec)
	if r.Call.Signature == "" {
		r.note("No unambiguous ABI method decoded the calldata.")
	} else if r.Call.Uncertain {
		r.note("The available ABI is a candidate for this execution position.")
	}
}

// Simulate explains an eth_call without signing or broadcasting. Gas estimates use latest state.
func Simulate(ctx context.Context, client *evmkit.Client, msg evmkit.Call, at evmkit.BlockRef, opts Options) (Result, error) {
	if client == nil {
		return Result{}, errors.New("explain: client required")
	}

	if at == "" {
		at = evmkit.Latest
	}

	r := Result{
		Version:        1,
		ChainID:        client.ChainID(),
		Status:         "simulation_succeeded",
		Classification: "simulation",

		RetryGuidance:   "insufficient_evidence",
		SimulationBlock: at,
		To:              msg.To,
		From:            &msg.From,
		Calldata:        msg.Data,
		Evidence:        []string{"eth_call"},
	}

	r.Gas.Limit = msg.Gas
	if msg.Value != nil {
		r.Value = msg.Value.String()
	}

	spec := opts.ABI
	if spec == nil && msg.To != nil {
		spec = r.resolve(ctx, opts, *msg.To)
	}

	r.describeCall(spec)
	r.note("Simulation uses the selected block state. It cannot establish the outcome of historical or future transaction execution.")

	data, err := client.Call(ctx, msg, at)

	var revert *evmkit.RevertError
	switch {
	case errors.As(err, &revert):
		r.Status, r.Classification = "simulation_reverted", "simulated_execution_failure"
		r.Revert = decodeRevert(revert.Data, "simulation", spec)
	case err != nil:
		return r, contextError(ctx, err)
	default:
		r.ReturnData = data

		if at == evmkit.Latest {
			estimate, err := client.EstimateGas(ctx, msg)
			if err != nil {
				r.note("Gas estimation was unavailable.")
			} else {
				r.Gas.Estimate = &estimate
			}
		}
	}

	return r, ctx.Err()
}

func contextError(ctx context.Context, err error) error {
	return errors.Join(ctx.Err(), err)
}
