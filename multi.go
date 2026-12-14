package evmkit

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// Multi groups read-only EVM calls for Multicall3.
type Multi struct {
	c     *Client
	ctx   context.Context
	calls []Call
}

// MultiResult describes one call in a batch.
type MultiResult struct {
	Data  []byte
	Err   error
	batch *Multi
}

// MultiValue locates and decodes one typed result in a Multicall batch.
type MultiValue[T any] struct {
	batch  *Multi
	err    error
	index  int
	decode func([]byte) (T, error)
}

// AddMulti adds an encoded call with a typed decoder to the batch.
func AddMulti[T any](m *Multi, to common.Address, data []byte, decode func([]byte) (T, error)) MultiValue[T] {
	result := MultiValue[T]{
		batch:  m,
		index:  len(m.calls),
		decode: decode,
	}

	m.Add(to, data)

	return result
}

// RejectedMultiValue carries an encoding error without adding a call to a batch.
func RejectedMultiValue[T any](err error) MultiValue[T] {
	return MultiValue[T]{
		err: err,
	}
}

// Get extracts a typed value from the results of the corresponding Multi.Do.
func (v MultiValue[T]) Get(results []MultiResult) (T, error) {
	var zero T

	if v.err != nil {
		return zero, v.err
	}

	if v.decode == nil || v.index >= len(results) || results[v.index].batch != v.batch {
		return zero, ErrMissingBatchResult
	}

	result := results[v.index]
	if result.Err != nil {
		return zero, result.Err
	}

	return v.decode(result.Data)
}

// Multi starts an explicit batch at latest state.
func (c *Client) Multi(ctx context.Context) *Multi {
	return &Multi{
		c:   c,
		ctx: ctx,
	}
}

// Add appends a contract call and returns the builder.
func (m *Multi) Add(to common.Address, data []byte) *Multi {
	m.calls = append(m.calls, Call{
		To:   &to,
		Data: append([]byte(nil), data...),
	})

	return m
}

const aggregateABI = `[{"type":"function","name":"aggregate3","stateMutability":"payable","inputs":[{"name":"calls","type":"tuple[]","components":[{"name":"target","type":"address"},{"name":"allowFailure","type":"bool"},{"name":"callData","type":"bytes"}]}],"outputs":[{"name":"returnData","type":"tuple[]","components":[{"name":"success","type":"bool"},{"name":"returnData","type":"bytes"}]}]}]`

// Do submits all calls and returns results in insertion order. Multicall3
// runs targets with its own address as msg.sender.
func (m *Multi) Do() ([]MultiResult, error) {
	results := make([]MultiResult, len(m.calls))
	for i := range results {
		results[i].batch = m
	}

	if len(m.calls) == 0 {
		return results, nil
	}

	if m.c.chain.Multicall3 == "" {
		if m.c.logger != nil {
			m.c.logger.Warn("evmkit Multicall3 address unavailable; using parallel reads")
		}

		var workers sync.WaitGroup
		workers.Add(min(16, len(m.calls)))

		jobs := make(chan int, len(m.calls))
		for i := range m.calls {
			jobs <- i
		}

		close(jobs)

		for range min(16, len(m.calls)) {
			go func() {
				defer workers.Done()

				for i := range jobs {
					results[i].Data, results[i].Err = m.c.Call(m.ctx, m.calls[i])
				}
			}()
		}

		workers.Wait()

		return results, nil
	}

	type aggregateCall struct {
		Target       common.Address
		AllowFailure bool
		CallData     []byte
	}

	type aggregateResult struct {
		Success    bool
		ReturnData []byte
	}

	calls := make([]aggregateCall, len(m.calls))
	for i, call := range m.calls {
		calls[i] = aggregateCall{
			*call.To,
			true,
			call.Data,
		}
	}

	spec, err := abi.JSON(strings.NewReader(aggregateABI))
	if err != nil {
		return nil, err
	}

	data, err := spec.Pack("aggregate3", calls)
	if err != nil {
		return nil, err
	}

	addr := common.HexToAddress(m.c.chain.Multicall3)

	output, err := m.c.Call(m.ctx, Call{
		To:   &addr,
		Data: data,
	})
	if err != nil {
		return nil, err
	}

	var decoded []aggregateResult
	if err = spec.UnpackIntoInterface(&decoded, "aggregate3", output); err != nil {
		return nil, err
	}

	if len(decoded) != len(calls) {
		return nil, fmt.Errorf("%w: Multicall3 returned the wrong number of results", ErrInvalidRPCResponse)
	}

	for i, r := range decoded {
		results[i].Data = r.ReturnData
		if !r.Success {
			reason, _ := abi.UnpackRevert(r.ReturnData)
			rev := &RevertError{
				Reason: reason,
				Data:   r.ReturnData,
			}
			copy(rev.Selector[:], r.ReturnData)
			results[i].Err = rev
		}
	}

	return results, nil
}
