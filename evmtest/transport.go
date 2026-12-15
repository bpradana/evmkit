package evmtest

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"strings"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
)

type chainTransport struct {
	ch *Chain
}

func (t *chainTransport) Close() error {
	return nil
}

func (t *chainTransport) RoundTrip(ctx context.Context, _ string, body []byte) ([]byte, error) {
	return exchange(body, func(req request) (response, bool) {
		fault, active := t.ch.fault(req.Method)
		if active && !fault.after {
			if fault.rejection != nil {
				return response{
					Version: "2.0",
					ID:      req.ID,
					Error:   fault.rejection,
				}, true
			}

			return response{}, false
		}

		result, err := t.call(ctx, req)
		reply := response{
			Version: "2.0",
			ID:      req.ID,
		}

		switch {
		case errors.Is(err, ethereum.NotFound):
			reply.Result = json.RawMessage("null")
		case err != nil:
			reply.Error = &RPCFailure{
				Code:    -32000,
				Message: err.Error(),
			}

			var code rpc.Error
			if errors.As(err, &code) {
				reply.Error.Code = code.ErrorCode()
			}

			var data rpc.DataError
			if errors.As(err, &data) {
				reply.Error.Data = data.ErrorData()
			}
		default:
			reply.Result, err = json.Marshal(result)
			if err != nil {
				reply.Error = &RPCFailure{
					Code:    -32603,
					Message: "could not encode response",
				}
			}
		}

		return reply, !active
	})
}

func (t *chainTransport) call(ctx context.Context, r request) (any, error) {
	c := t.ch.backend.Client()
	param := func(i int, target any) error {
		if i >= len(r.Params) {
			return errors.New("missing RPC argument")
		}

		return json.Unmarshal(r.Params[i], target)
	}
	block := func(i int) (*big.Int, error) {
		if i >= len(r.Params) {
			return nil, nil
		}

		var n rpc.BlockNumber
		if err := param(i, &n); err != nil {
			return nil, err
		}

		if n == rpc.LatestBlockNumber {
			return nil, nil
		}

		return big.NewInt(int64(n)), nil
	}

	switch r.Method {
	case "eth_chainId":
		v, err := c.ChainID(ctx)
		return (*hexutil.Big)(v), err
	case "eth_blockNumber":
		v, err := c.BlockNumber(ctx)
		return hexutil.Uint64(v), err
	case "eth_blobBaseFee":
		v, err := c.(interface {
			BlobBaseFee(context.Context) (*big.Int, error)
		}).BlobBaseFee(ctx)

		return (*hexutil.Big)(v), err
	case "eth_gasPrice":
		v, err := c.SuggestGasPrice(ctx)
		return (*hexutil.Big)(v), err
	case "eth_maxPriorityFeePerGas":
		v, err := c.SuggestGasTipCap(ctx)
		return (*hexutil.Big)(v), err
	case "eth_getBalance", "eth_getTransactionCount", "eth_getCode":
		var a common.Address
		if err := param(0, &a); err != nil {
			return nil, err
		}

		ref, err := block(1)
		if err != nil {
			return nil, err
		}

		pending := ref != nil && ref.Int64() == int64(rpc.PendingBlockNumber)

		switch r.Method {
		case "eth_getBalance":
			v, err := c.BalanceAt(ctx, a, ref)
			if pending {
				v, err = c.PendingBalanceAt(ctx, a)
			}

			return (*hexutil.Big)(v), err
		case "eth_getTransactionCount":
			var nonce uint64
			if pending {
				nonce, err = c.PendingNonceAt(ctx, a)
			} else {
				nonce, err = c.NonceAt(ctx, a, ref)
			}

			return hexutil.Uint64(nonce), err
		default:
			var code []byte
			if pending {
				code, err = c.PendingCodeAt(ctx, a)
			} else {
				code, err = c.CodeAt(ctx, a, ref)
			}

			return hexutil.Bytes(code), err
		}
	case "eth_call", "eth_estimateGas":
		var m struct {
			From                 common.Address
			To                   *common.Address
			Value                *hexutil.Big
			GasPrice             *hexutil.Big
			MaxFeePerGas         *hexutil.Big
			MaxPriorityFeePerGas *hexutil.Big
			Gas                  hexutil.Uint64
			Input                hexutil.Bytes
			AccessList           types.AccessList
			BlobVersionedHashes  []common.Hash
			MaxFeePerBlobGas     *hexutil.Big
			AuthorizationList    []types.SetCodeAuthorization
		}
		if err := param(0, &m); err != nil {
			return nil, err
		}

		msg := ethereum.CallMsg{
			From:              m.From,
			To:                m.To,
			Value:             (*big.Int)(m.Value),
			GasPrice:          (*big.Int)(m.GasPrice),
			GasFeeCap:         (*big.Int)(m.MaxFeePerGas),
			GasTipCap:         (*big.Int)(m.MaxPriorityFeePerGas),
			Gas:               uint64(m.Gas),
			Data:              m.Input,
			AccessList:        m.AccessList,
			BlobHashes:        m.BlobVersionedHashes,
			BlobGasFeeCap:     (*big.Int)(m.MaxFeePerBlobGas),
			AuthorizationList: m.AuthorizationList,
		}
		if r.Method == "eth_estimateGas" {
			v, err := c.EstimateGas(ctx, msg)
			return hexutil.Uint64(v), err
		}

		ref, err := block(1)
		if err != nil {
			return nil, err
		}

		if ref != nil && ref.Int64() == int64(rpc.PendingBlockNumber) {
			v, err := c.PendingCallContract(ctx, msg)
			return hexutil.Bytes(v), err
		}

		v, err := c.CallContract(ctx, msg, ref)

		return hexutil.Bytes(v), err
	case "eth_sendRawTransaction":
		var raw hexutil.Bytes
		if err := param(0, &raw); err != nil {
			return nil, err
		}

		tx := new(types.Transaction)
		if err := tx.UnmarshalBinary(raw); err != nil {
			return nil, err
		}

		return tx.Hash(), c.SendTransaction(ctx, tx)
	case "eth_getTransactionReceipt", "eth_getTransactionByHash":
		var h common.Hash
		if err := param(0, &h); err != nil {
			return nil, err
		}

		if r.Method == "eth_getTransactionReceipt" {
			receipt, err := c.TransactionReceipt(ctx, h)
			if err != nil && strings.Contains(err.Error(), "transaction indexing is in progress") {
				return nil, ethereum.NotFound
			}

			return receipt, err
		}

		tx, pending, err := c.TransactionByHash(ctx, h)
		if err != nil {
			return nil, err
		}

		result, err := transactionObject(tx)
		if err != nil {
			return nil, err
		}

		if !pending {
			receipt, err := c.TransactionReceipt(ctx, h)
			if err != nil {
				return nil, err
			}

			result["blockNumber"] = (*hexutil.Big)(receipt.BlockNumber)
			result["blockHash"] = receipt.BlockHash
		}

		return result, nil
	case "eth_getBlockByNumber", "eth_getBlockByHash":
		var full bool
		if err := param(1, &full); err != nil {
			return nil, err
		}

		var (
			b   *types.Block
			err error
		)

		if r.Method == "eth_getBlockByHash" {
			var h common.Hash
			if err = param(0, &h); err != nil {
				return nil, err
			}

			b, err = c.BlockByHash(ctx, h)
		} else {
			ref, refErr := block(0)
			if refErr != nil {
				return nil, refErr
			}

			b, err = c.BlockByNumber(ctx, ref)
		}

		if err != nil {
			return nil, err
		}

		body, err := b.Header().MarshalJSON()
		if err != nil {
			return nil, err
		}

		var result map[string]any
		if err = json.Unmarshal(body, &result); err != nil {
			return nil, err
		}

		txs := make([]any, len(b.Transactions()))
		for i, tx := range b.Transactions() {
			if !full {
				txs[i] = tx.Hash()
				continue
			}

			obj, err := transactionObject(tx)
			if err != nil {
				return nil, err
			}

			obj["blockHash"] = b.Hash()
			obj["blockNumber"] = (*hexutil.Big)(b.Number())
			txs[i] = obj
		}

		uncles := make([]common.Hash, len(b.Uncles()))
		for i, h := range b.Uncles() {
			uncles[i] = h.Hash()
		}

		result["transactions"], result["uncles"], result["withdrawals"] = txs, uncles, b.Withdrawals()

		return result, nil
	case "eth_getLogs":
		var q struct {
			FromBlock *rpc.BlockNumber
			ToBlock   *rpc.BlockNumber
			BlockHash *common.Hash
			Address   []common.Address
			Topics    [][]common.Hash
		}
		if err := param(0, &q); err != nil {
			return nil, err
		}

		query := ethereum.FilterQuery{
			BlockHash: q.BlockHash,
			Addresses: q.Address,
			Topics:    q.Topics,
		}
		if q.FromBlock != nil {
			query.FromBlock = big.NewInt(int64(*q.FromBlock))
		}

		if q.ToBlock != nil {
			query.ToBlock = big.NewInt(int64(*q.ToBlock))
		}

		logs, err := c.FilterLogs(ctx, query)
		if logs == nil {
			logs = []types.Log{}
		}

		return logs, err
	default:
		return nil, &methodUnsupported{}
	}
}

type methodUnsupported struct{}

func (*methodUnsupported) Error() string {
	return "evmtest: RPC method unavailable"
}
func (*methodUnsupported) ErrorCode() int {
	return -32601
}

func transactionObject(tx *types.Transaction) (map[string]any, error) {
	data, err := tx.MarshalJSON()
	if err != nil {
		return nil, err
	}

	var result map[string]any
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}

	from, err := types.Sender(types.LatestSignerForChainID(tx.ChainId()), tx)
	if err != nil {
		return nil, err
	}

	result["from"] = from

	return result, nil
}
