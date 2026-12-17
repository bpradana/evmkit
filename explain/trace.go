package explain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"time"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

// Frame models a bounded callTracer frame with optional ABI decoding.
type Frame struct {
	Type    string          `json:"type"`
	From    common.Address  `json:"from"`
	To      *common.Address `json:"to,omitempty"`
	Input   hexutil.Bytes   `json:"input"`
	Output  hexutil.Bytes   `json:"output,omitempty"`
	Value   *hexutil.Big    `json:"value,omitempty"`
	Gas     hexutil.Uint64  `json:"gas,omitempty"`
	GasUsed hexutil.Uint64  `json:"gasUsed,omitempty"`
	Error   string          `json:"error,omitempty"`
	Call    *Call           `json:"call,omitempty"`
	Revert  *Revert         `json:"revert,omitempty"`
	Calls   []Frame         `json:"calls,omitempty"`
}

func (r *Result) describeTrace(ctx context.Context, client *evmkit.Client, opts Options, cache map[common.Address]*ABI) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var raw json.RawMessage
	if err := client.RPC().CallContext(ctx, &raw, "debug_traceTransaction", *r.Hash, map[string]string{"tracer": "callTracer", "timeout": "5s"}); err != nil {
		r.note("The provider could not supply a call trace.")
		return
	}

	if len(raw) > 1<<20 {
		r.note("The call trace exceeds the 1 MiB decoding limit.")
		return
	}

	remaining := 512

	frame, err := r.decodeFrame(ctx, raw, opts, cache, 0, &remaining)
	if err != nil || frame.From != *r.From || !bytes.Equal(frame.Input, r.Calldata) || frame.To == nil && r.To != nil ||
		frame.To != nil && r.To != nil && *frame.To != *r.To {
		r.note("The call trace exceeded decoding limits or disagreed with the transaction.")
		return
	}

	again, err := client.HeaderByNumber(ctx, new(big.Int).SetUint64(r.Mined.Block))
	if err != nil || again == nil || again.Hash() != r.Mined.BlockHash {
		r.note("Canonical block could not be reconfirmed after fetching the trace.")
		return
	}

	r.Trace = &frame

	r.Evidence = append(r.Evidence, "provider_call_trace")
	if r.Status == "succeeded" && frame.Error == "" {
		r.addInternalValue(frame.Calls)
	}

	if r.Status != "reverted" {
		return
	}

	r.Revert = frame.Revert
	switch {
	case frame.Error == "out of gas":
		r.Classification, r.RetryGuidance = "out_of_gas", "review_gas_limit"
	case r.Revert != nil && r.Revert.Signature == "Panic(uint256)":
		r.Classification, r.RetryGuidance = "solidity_panic", "investigate_contract_execution"
	case r.Revert != nil && r.Revert.Signature != "" && !r.Revert.Uncertain:
		r.Classification, r.RetryGuidance = "contract_revert", "review_arguments_and_state"
	}
}

func (r *Result) decodeFrame(ctx context.Context, raw json.RawMessage, opts Options, cache map[common.Address]*ABI, depth int, remaining *int) (Frame, error) {
	if depth >= 32 || *remaining <= 0 || ctx.Err() != nil {
		return Frame{}, errors.New("explain: trace exceeds limits")
	}

	*remaining--

	var data struct {
		Frame
		Children []json.RawMessage `json:"calls"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return Frame{}, err
	}

	frame := data.Frame
	// Only this process may attach decoded diagnostics to provider frames.
	frame.Call, frame.Revert, frame.Calls = nil, nil, nil
	if frame.Type == "" {
		return Frame{}, errors.New("explain: trace has no call type")
	}

	var spec *ABI

	if frame.To != nil {
		var ok bool

		spec, ok = cache[*frame.To]
		if !ok {
			spec = r.resolve(ctx, opts, *frame.To)
			cache[*frame.To] = spec
		}
	}

	if frame.Type != "CREATE" && frame.Type != "CREATE2" {
		frame.Call = decodeCall(frame.Input, spec)
	}

	if frame.Error != "" && len(frame.Output) > 0 {
		frame.Revert = decodeRevert(frame.Output, "provider_call_trace", spec)
	}

	for _, child := range data.Children {
		next, err := r.decodeFrame(ctx, child, opts, cache, depth+1, remaining)
		if err != nil {
			return Frame{}, err
		}

		frame.Calls = append(frame.Calls, next)
	}

	return frame, nil
}

func (r *Result) addInternalValue(children []Frame) {
	for _, frame := range children {
		if frame.Error != "" {
			continue
		}

		if frame.To != nil && frame.Value != nil && (*big.Int)(frame.Value).Sign() > 0 &&
			(frame.Type == "CALL" || frame.Type == "CREATE" || frame.Type == "CREATE2") {
			r.Movements = append(r.Movements, Movement{
				Kind:     "native",
				Evidence: "successful_call_trace_value",
				From:     frame.From,
				To:       *frame.To,
				Amount:   (*big.Int)(frame.Value).String(),
			})
		}

		r.addInternalValue(frame.Calls)
	}
}
