package evmkit

import (
	"context"
	"encoding/json"
	"errors"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

// StateOverrides replaces selected account fields for a simulation.
type StateOverrides map[common.Address]ethereum.OverrideAccount

// CallOverrides supplies temporary account and block state for an eth_call.
type CallOverrides struct {
	State StateOverrides
	Block *ethereum.BlockOverrides
}

// CallWithOverrides executes an eth_call with temporary state and block values
// on providers that support overrides.
func (c *Client) CallWithOverrides(ctx context.Context, msg Call, overrides CallOverrides, at ...BlockRef) ([]byte, error) {
	return c.call(ctx, msg, overrides, at)
}

// SimulationBlock defines calls that run sequentially within a simulated block.
type SimulationBlock struct {
	Calls     []Call
	Overrides CallOverrides
}

// SimulationOptions controls eth_simulateV1.
type SimulationOptions struct {
	Blocks         []SimulationBlock
	TraceTransfers bool
	Validate       bool
}

// SimulatedBlock contains a simulated block's identity and its call results.
type SimulatedBlock struct {
	Number hexutil.Uint64  `json:"number"`
	Hash   common.Hash     `json:"hash"`
	Calls  []SimulatedCall `json:"calls"`
}

// SimulatedCall contains the outcome of one call in a simulated block.
type SimulatedCall struct {
	ReturnData hexutil.Bytes  `json:"returnData"`
	GasUsed    hexutil.Uint64 `json:"gasUsed"`
	Status     hexutil.Uint64 `json:"status"`
	Logs       []types.Log    `json:"logs"`
	Error      *RPCError      `json:"error"`
}

// SimulateV1 simulates one or more blocks on a provider supporting eth_simulateV1.
// State changes are visible to later simulated calls and never committed.
func (c *Client) SimulateV1(ctx context.Context, opts SimulationOptions, at ...BlockRef) ([]SimulatedBlock, error) {
	base, err := blockArg(at)
	if err != nil {
		return nil, err
	}

	if len(opts.Blocks) == 0 {
		return nil, errors.New("evmkit: simulation requires at least one block")
	}

	type block struct {
		Calls []map[string]any         `json:"calls"`
		State StateOverrides           `json:"stateOverrides,omitempty"`
		Block *ethereum.BlockOverrides `json:"blockOverrides,omitempty"`
	}

	request := struct {
		Blocks         []block `json:"blockStateCalls"`
		TraceTransfers bool    `json:"traceTransfers"`
		Validate       bool    `json:"validation"`
	}{
		TraceTransfers: opts.TraceTransfers,
		Validate:       opts.Validate,
	}

	for _, input := range opts.Blocks {
		next := block{
			Calls: make([]map[string]any, len(input.Calls)),
			State: input.Overrides.State,
			Block: input.Overrides.Block,
		}
		for i, call := range input.Calls {
			next.Calls[i] = callArgs(call)
		}

		request.Blocks = append(request.Blocks, next)
	}

	var result []SimulatedBlock

	err = c.RPC().CallContext(ctx, &result, "eth_simulateV1", request, base)

	return result, err
}

// SimulateWithOverrides runs a transaction with temporary account and block
// state and reports its measured gas use through eth_simulateV1.
func (w *Wallet) SimulateWithOverrides(ctx context.Context, tx Tx, overrides CallOverrides, at ...BlockRef) (*SimResult, error) {
	if tx.To == (common.Address{}) {
		return nil, ErrMissingRecipient
	}

	blocks, err := w.c.SimulateV1(ctx, SimulationOptions{
		Blocks: []SimulationBlock{
			{
				Calls:     []Call{txCall(w.Address(), tx, false)},
				Overrides: overrides,
			},
		},
	}, at...)
	if err != nil {
		return nil, err
	}

	if len(blocks) != 1 || len(blocks[0].Calls) != 1 {
		return nil, errors.New("evmkit: invalid single-call simulation result")
	}

	call := blocks[0].Calls[0]
	if call.Status != 1 {
		var revert RPCError
		if call.Error != nil {
			revert = *call.Error
			revert.Method = "eth_simulateV1"

			revert.cause = classify(&wireError{
				Code:    revert.Code,
				Message: revert.Message,
			})
			if !errors.Is(revert.cause, ErrReverted) {
				return nil, &revert
			}
		}

		if len(revert.Data) == 0 && len(call.ReturnData) > 0 {
			revert.Data, _ = json.Marshal(call.ReturnData)
		}

		return nil, w.c.decodeRevert(&revert, true)
	}

	return &SimResult{
		Data:    call.ReturnData,
		GasUsed: uint64(call.GasUsed),
	}, nil
}
