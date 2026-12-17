package explain

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"math/big"
	"reflect"
	"strings"

	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

func decodeCall(data []byte, source *ABI) *Call {
	if len(data) < 4 {
		return nil
	}

	out := &Call{
		Selector: hexutil.Encode(data[:4]),
	}
	if source == nil {
		return out
	}

	var method *abi.Method

	for _, candidate := range source.Spec.Methods {
		if !bytes.Equal(candidate.ID, data[:4]) {
			continue
		}

		if method != nil {
			return out
		}

		method = &candidate
	}

	if method == nil {
		return out
	}

	values, err := method.Inputs.Unpack(data[4:])
	if err != nil {
		return out
	}
	// Repacking rejects non-canonical encodings and selector collisions with incompatible arguments.
	encoded, err := method.Inputs.Pack(values...)
	if err != nil || !bytes.Equal(encoded, data[4:]) {
		return out
	}

	out.Signature, out.ABI, out.Uncertain = method.Sig, source.Source, source.Uncertain
	out.Arguments = arguments(method.Inputs, values)

	return out
}

func arguments(inputs abi.Arguments, values []any) []Argument {
	out := make([]Argument, 0, len(inputs))
	for i, in := range inputs {
		arg := Argument{
			Name: in.Name,
			Type: in.Type.String(),
		}
		arg.TopicHash = in.Indexed && (in.Type.T == abi.StringTy || in.Type.T == abi.BytesTy ||
			in.Type.T == abi.ArrayTy || in.Type.T == abi.SliceTy || in.Type.T == abi.TupleTy)
		arg.Value = value(in.Type, reflect.ValueOf(values[i]), 0)
		out = append(out, arg)
	}

	return out
}

func value(t abi.Type, v reflect.Value, depth int) any {
	if depth > 32 {
		return nil
	}

	if v.CanInterface() {
		switch n := v.Interface().(type) {
		case *big.Int:
			return n.String()
		case common.Address, common.Hash:
			return n
		}
	}

	switch v.Kind() {
	case reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprint(v.Int())
	case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return fmt.Sprint(v.Uint())
	case reflect.Array, reflect.Slice:
		if v.Type().Elem().Kind() == reflect.Uint8 && (t.T == abi.BytesTy || t.T == abi.FixedBytesTy || t.T == abi.FunctionTy) {
			buf := make([]byte, v.Len())
			for i := range buf {
				buf[i] = byte(v.Index(i).Uint())
			}

			return "0x" + hex.EncodeToString(buf)
		}

		if t.Elem == nil {
			return nil
		}

		values := make([]any, v.Len())
		for i := range values {
			values[i] = value(*t.Elem, v.Index(i), depth+1)
		}

		return values
	case reflect.Struct:
		if t.T != abi.TupleTy {
			return nil
		}

		args := make([]Argument, len(t.TupleElems))
		for i, elem := range t.TupleElems {
			args[i] = Argument{
				Name:  t.TupleRawNames[i],
				Type:  elem.String(),
				Value: value(*elem, v.Field(i), depth+1),
			}
		}

		return args
	default:
		if v.CanInterface() {
			return v.Interface()
		}

		return nil
	}
}

func decodeRevert(data []byte, evidence string, spec *ABI) *Revert {
	out := &Revert{
		Data:     data,
		Evidence: evidence,
	}
	if len(data) < 4 {
		return out
	}

	out.Selector = hexutil.Encode(data[:4])
	if reason, err := abi.UnpackRevert(data); err == nil {
		out.Reason = reason
		switch out.Selector {
		case "0x08c379a0":
			out.Signature = "Error(string)"
			out.Arguments = []Argument{{
				Name:  "message",
				Type:  "string",
				Value: reason,
			}}
		case "0x4e487b71":
			out.Signature = "Panic(uint256)"
			out.Arguments = []Argument{{
				Name:  "code",
				Type:  "uint256",
				Value: new(big.Int).SetBytes(data[4:]).String(),
			}}
		}

		return out
	}

	if spec == nil {
		return out
	}

	var found *abi.Error

	for _, candidate := range spec.Spec.Errors {
		if !bytes.Equal(candidate.ID[:4], data[:4]) {
			continue
		}

		if found != nil {
			return out
		}

		found = &candidate
	}

	if found == nil {
		return out
	}

	values, err := found.Inputs.Unpack(data[4:])
	if err == nil {
		out.Signature, out.Uncertain = found.Sig, spec.Uncertain
		out.Arguments = arguments(found.Inputs, values)
	}

	return out
}

func (r *Result) describeEvents(ctx context.Context, opts Options, logs []*types.Log, cache map[common.Address]*ABI) {
	for _, raw := range logs {
		if raw == nil || raw.Removed || raw.BlockHash != r.Mined.BlockHash || raw.BlockNumber != r.Mined.Block ||
			raw.TxHash != *r.Hash || raw.TxIndex != r.Mined.TransactionIndex {
			r.note("Receipt contains logs inconsistent with the transaction or block.")
			continue
		}

		event := Event{
			Raw: *raw,
		}

		spec, ok := cache[raw.Address]
		if !ok {
			spec = r.resolve(ctx, opts, raw.Address)
			cache[raw.Address] = spec
		}

		if spec != nil && len(raw.Topics) > 0 {
			e, err := spec.Spec.EventByID(raw.Topics[0])
			if err == nil && !e.Anonymous {
				values, err := contract.EventValues(*e, *raw)
				if err == nil {
					event.Signature, event.ABI, event.Uncertain = e.Sig, spec.Source, spec.Uncertain
					event.Arguments = arguments(e.Inputs, values)
				}
			}
		}

		r.Events = append(r.Events, event)
		if r.Status == "succeeded" {
			r.Movements = append(r.Movements, tokenMovements(*raw)...)
		}
	}
}

var transferABI = func() abi.ABI {
	spec, err := abi.JSON(strings.NewReader(`[
{"type":"event","name":"Transfer","inputs":[{"name":"from","type":"address","indexed":true},{"name":"to","type":"address","indexed":true},{"name":"value","type":"uint256"}]},
{"type":"event","name":"Transfer","inputs":[{"name":"from","type":"address","indexed":true},{"name":"to","type":"address","indexed":true},{"name":"tokenId","type":"uint256","indexed":true}]},
{"type":"event","name":"TransferSingle","inputs":[{"name":"operator","type":"address","indexed":true},{"name":"from","type":"address","indexed":true},{"name":"to","type":"address","indexed":true},{"name":"id","type":"uint256"},{"name":"value","type":"uint256"}]},
{"type":"event","name":"TransferBatch","inputs":[{"name":"operator","type":"address","indexed":true},{"name":"from","type":"address","indexed":true},{"name":"to","type":"address","indexed":true},{"name":"ids","type":"uint256[]"},{"name":"values","type":"uint256[]"}]}
]`))
	if err != nil {
		panic(err)
	}

	return spec
}()

func tokenMovements(raw types.Log) []Movement {
	if len(raw.Topics) == 0 {
		return nil
	}

	base := Movement{
		Evidence: "token_transfer_event",
		Token:    &raw.Address,
		LogIndex: &raw.Index,
	}
	for name, e := range transferABI.Events {
		if e.ID != raw.Topics[0] {
			continue
		}

		if name == "Transfer" && len(raw.Data) != 32 || name == "Transfer0" && len(raw.Data) != 0 {
			continue
		}

		values, err := contract.EventValues(e, raw)
		if err != nil {
			continue
		}

		switch name {
		case "Transfer":
			base.Kind, base.From, base.To, base.Amount = "erc20", values[0].(common.Address), values[1].(common.Address), values[2].(*big.Int).String()
		case "Transfer0":
			base.Kind, base.From, base.To, base.Amount, base.TokenID = "erc721", values[0].(common.Address), values[1].(common.Address), "1", values[2].(*big.Int).String()
		case "TransferSingle":
			base.Kind, base.From, base.To = "erc1155", values[1].(common.Address), values[2].(common.Address)
			base.TokenID, base.Amount = values[3].(*big.Int).String(), values[4].(*big.Int).String()
		case "TransferBatch":
			base.Kind, base.From, base.To = "erc1155", values[1].(common.Address), values[2].(common.Address)

			ids, amounts := values[3].([]*big.Int), values[4].([]*big.Int)
			if len(ids) != len(amounts) || len(ids) > 4096 {
				return nil
			}

			batch := make([]Movement, len(ids))
			for i := range ids {
				batch[i] = base
				batch[i].TokenID, batch[i].Amount = ids[i].String(), amounts[i].String()
			}

			return batch
		}

		return []Movement{base}
	}

	return nil
}
