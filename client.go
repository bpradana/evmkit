package evmkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bpradana/evmkit/chains"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	gethrpc "github.com/ethereum/go-ethereum/rpc"
)

// Client owns RPC connections and configuration. Close cancels outstanding
// requests, event streams, automatic batch flushes, and receipt reorg monitors,
// and waits for tracked work to exit.
type Client struct {
	settings
	cfg                  Config
	endpoints            []*endpoint
	handler              Handler
	life                 context.Context
	cancel               context.CancelFunc
	mu                   sync.Mutex
	active               sync.WaitGroup
	closed               bool
	closeOnce            sync.Once
	volatileStoreWarning sync.Once
	closeErr             error
	requestID            atomic.Uint64
	rpcSlots             chan struct{}
	rotation             atomic.Uint64
	rawEth               *ethclient.Client
	routedEth            *ethclient.Client
	ownedENS             *Client
	ensCache             sync.Map
	accounts             sync.Map
	poolKeys             sync.Map
	customErrors         sync.Map
	batcher              *autoBatcher
}

func connect(ctx context.Context, s settings) (*Client, error) {
	var instrumentation []Middleware

	for _, t := range s.telemetry {
		s.hooks = ComposeHooks(s.hooks, t.Hooks)
		if t.RPC != nil {
			instrumentation = append(instrumentation, t.RPC)
		}
	}

	life, cancel := context.WithCancel(context.Background())

	c := &Client{
		settings: s,
		cfg:      s.Config,
		life:     life,
		cancel:   cancel,
		rpcSlots: make(chan struct{}, s.RPCConcurrency),
	}
	if c.transport == nil {
		c.transport = &defaultTransport{
			http: &http.Client{
				Transport: defaultHTTPTransport(),
				CheckRedirect: func(*http.Request, []*http.Request) error {
					return http.ErrUseLastResponse
				},
			},
			ws: make(map[string]*gethrpc.Client),
		}
	}

	for _, url := range s.RPC {
		c.endpoints = append(c.endpoints, &endpoint{
			url:     url,
			gate:    make(chan struct{}, 1),
			handler: wrap(c.exchange, append(slices.Clone(instrumentation), s.inner[url]...)),
		})
	}

	c.handler = wrap(c.route, s.outer)

	var errs []error

	for _, ep := range c.endpoints {
		id, err := c.endpointChainID(ctx, ep, c.chain.ID)
		if err != nil {
			if errors.Is(err, ErrWrongChain) {
				return nil, errors.Join(err, c.Close())
			}

			errs = append(errs, err)

			continue
		}

		if c.chain.ID == 0 {
			c.chain = chains.Lookup(id)
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, c.Close())
	}

	if c.cfg.Mode == "live" {
		if c.store == nil {
			c.store = NewMemoryStore(c.chain.ID)
		} else if c.store.ChainID() != c.chain.ID {
			return nil, errors.Join(ErrWrongChain, c.Close())
		}
	}

	c.cfg.ChainID = c.chain.ID
	if c.cache == nil {
		c.cache = newCache()
	}

	c.handler = cachedReads(c.handler, c.cache, c.ChainID())

	var first string

	for _, ep := range c.endpoints {
		if ep.verified.Load() {
			first = ep.url
			break
		}
	}

	if first == "" {
		return nil, fmt.Errorf("evmkit: dial: %w", errors.Join(append(errs, c.Close())...))
	}

	routed, err := gethrpc.DialOptions(ctx, "http://evmkit.invalid", gethrpc.WithHTTPClient(&http.Client{
		Transport: bridge{
			c,
		},
	}))
	if err != nil {
		return nil, errors.Join(err, c.Close())
	}

	c.routedEth = ethclient.NewClient(routed)

	rawCtx, stopRaw := context.WithTimeout(ctx, s.Timeout)
	defer stopRaw()

	raw, err := gethrpc.DialContext(rawCtx, first)
	if err == nil {
		c.rawEth = ethclient.NewClient(raw)
	}

	if s.ENSRPC != "" && s.ens == nil {
		ens, err := Dial(ctx, s.ENSRPC, WithChain(chains.Ethereum()), WithReadOnly())
		if err != nil {
			return nil, fmt.Errorf("evmkit: ENS RPC: %w", errors.Join(err, c.Close()))
		}

		c.ownedENS, c.ens = ens, ens
	}

	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, c.Close())
	}

	if c.cfg.AutoBatch {
		c.batcher = &autoBatcher{
			c: c,
		}
	}

	if c.logger != nil {
		c.logger.Info("evmkit client connected", "chain", c.chain.ID, "mode", c.cfg.Mode)
	}

	return c, nil
}

func defaultHTTPTransport() *http.Transport {
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		return transport.Clone()
	}

	return &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		ForceAttemptHTTP2: true,
	}
}

func (c *Client) activity(ctx context.Context) (context.Context, func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.closed {
		return nil, nil, ErrClosed
	}

	c.active.Add(1)

	child, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.life, cancel)

	return child, func() {
		stop()
		cancel()
		c.active.Done()
	}, nil
}

// Close cancels work and closes the client's owned connections. Close is idempotent.
func (c *Client) Close() error {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.cancel()
		c.mu.Unlock()
		c.active.Wait()

		if c.routedEth != nil {
			c.routedEth.Close()
		}

		if c.rawEth != nil {
			c.rawEth.Close()
		}

		if c.ownedENS != nil {
			c.closeErr = c.ownedENS.Close()
		}

		c.closeErr = errors.Join(c.closeErr, c.transport.Close())
	})

	return c.closeErr
}

// ChainID returns the verified network ID.
func (c *Client) ChainID() uint64 {
	return c.chain.ID
}

// Chain returns a copy of the selected network metadata.
func (c *Client) Chain() chains.Chain {
	chain := c.chain
	chain.RPC = append([]string(nil), chain.RPC...)

	return chain
}

// Config returns a copy of the effective configuration.
func (c *Client) Config() Config {
	cfg := c.cfg
	cfg.RPC = append([]string(nil), cfg.RPC...)
	simulate := *cfg.Simulate
	cfg.Simulate = &simulate

	return cfg
}

// RPC returns the routed JSON-RPC escape hatch.
func (c *Client) RPC() RPC {
	return rpcClient{
		c,
	}
}

// Eth returns a direct go-ethereum connection in live mode. It bypasses evmkit
// middleware and routing and may be nil if the direct connection failed.
// In safety modes Eth uses the protected RPC pipeline.
func (c *Client) Eth() *ethclient.Client {
	if c.cfg.Mode != "live" {
		return c.routedEth
	}

	return c.rawEth
}

// BlockRef selects a block tag, number, or hash.
type BlockRef string

const (
	// Latest selects the latest canonical block.
	Latest BlockRef = "latest"
	// Safe selects the chain's safe block.
	Safe BlockRef = "safe"
	// Finalized selects the chain's finalized block.
	Finalized BlockRef = "finalized"
	// PendingBlock selects the pending block state.
	PendingBlock BlockRef = "pending"
)

// AtBlock selects an exact block number.
func AtBlock(n uint64) BlockRef {
	return BlockRef(hexutil.EncodeUint64(n))
}

// AtHash selects an exact block hash.
func AtHash(h common.Hash) BlockRef {
	return BlockRef("hash:" + h.Hex())
}

func blockArg(at []BlockRef) (any, error) {
	if len(at) == 0 {
		return string(Latest), nil
	}

	if len(at) > 1 {
		return nil, fmt.Errorf("%w: expected one block selector", ErrInvalidBlock)
	}

	raw := string(at[0])
	switch at[0] {
	case "", Latest:
		return string(Latest), nil
	case Safe, Finalized, PendingBlock:
		return raw, nil
	}

	if hex, ok := strings.CutPrefix(raw, "hash:"); ok {
		var hash common.Hash
		if err := hash.UnmarshalText([]byte(hex)); err != nil {
			return nil, fmt.Errorf("%w: invalid block hash", ErrInvalidBlock)
		}

		return gethrpc.BlockNumberOrHashWithHash(hash, false), nil
	}

	if _, err := hexutil.DecodeBig(raw); err != nil {
		return nil, ErrInvalidBlock
	}

	return raw, nil
}

// Call is a transaction-shaped message used for reads and simulation.
type Call = ethereum.CallMsg

// TxInfo contains a transaction and whether it is pending.
type TxInfo struct {
	Transaction *types.Transaction
	Pending     bool
	Hash        common.Hash
}

// BlockNumber reads the current head height.
func (c *Client) BlockNumber(ctx context.Context) (uint64, error) {
	var v hexutil.Uint64

	err := c.RPC().CallContext(ctx, &v, "eth_blockNumber")

	return uint64(v), err
}

// Block reads a full block.
func (c *Client) Block(ctx context.Context, at BlockRef) (*types.Block, error) {
	arg, err := blockArg([]BlockRef{at})
	if err != nil {
		return nil, err
	}

	if hash, ok := arg.(gethrpc.BlockNumberOrHash); ok {
		return c.routedEth.BlockByHash(ctx, *hash.BlockHash)
	}

	var number gethrpc.BlockNumber

	data, _ := json.Marshal(arg)
	if err = number.UnmarshalJSON(data); err != nil {
		return nil, err
	}

	return c.routedEth.BlockByNumber(ctx, big.NewInt(int64(number)))
}

// Balance reads an address balance in wei at a selected block.
func (c *Client) Balance(ctx context.Context, addr common.Address, at ...BlockRef) (*big.Int, error) {
	block, err := blockArg(at)
	if err != nil {
		return nil, err
	}

	var v hexutil.Big
	if err = c.RPC().CallContext(ctx, &v, "eth_getBalance", addr, block); err != nil {
		return nil, err
	}

	return (*big.Int)(&v), nil
}

// Nonce reads the transaction count at a selected block. With no selector
// it reads pending state for use in transaction submission.
func (c *Client) Nonce(ctx context.Context, addr common.Address, at ...BlockRef) (uint64, error) {
	if len(at) == 0 {
		return c.PendingNonceAt(ctx, addr)
	}

	block, err := blockArg(at)
	if err != nil {
		return 0, err
	}

	var nonce hexutil.Uint64

	err = c.RPC().CallContext(ctx, &nonce, "eth_getTransactionCount", addr, block)

	return uint64(nonce), err
}

// Code reads contract bytecode at a selected block, defaulting to latest.
func (c *Client) Code(ctx context.Context, addr common.Address, at ...BlockRef) ([]byte, error) {
	block, err := blockArg(at)
	if err != nil {
		return nil, err
	}

	var code hexutil.Bytes

	err = c.RPC().CallContext(ctx, &code, "eth_getCode", addr, block)

	return code, err
}

// Call executes eth_call at the requested block and decodes reverts.
func (c *Client) Call(ctx context.Context, msg Call, at ...BlockRef) ([]byte, error) {
	return c.call(ctx, msg, CallOverrides{}, at)
}

func (c *Client) call(ctx context.Context, msg Call, overrides CallOverrides, at []BlockRef) ([]byte, error) {
	block, err := blockArg(at)
	if err != nil {
		return nil, err
	}

	args := callArgs(msg)
	params := []any{args, block}

	if overrides.State != nil || overrides.Block != nil {
		state := overrides.State
		if state == nil {
			state = StateOverrides{}
		}

		params = append(params, state)
		if overrides.Block != nil {
			params = append(params, overrides.Block)
		}
	}

	var result hexutil.Bytes

	err = c.RPC().CallContext(ctx, &result, "eth_call", params...)
	if err != nil && errors.Is(err, ErrReverted) {
		rev := c.decodeRevert(err, false)
		if c.cfg.RevertTrace {
			trace := map[string]any{"tracer": "callTracer"}
			if overrides.State != nil {
				trace["stateOverrides"] = overrides.State
			}

			if overrides.Block != nil {
				trace["blockOverrides"] = overrides.Block
			}

			traceErr := c.RPC().CallContext(ctx, &rev.Trace, "debug_traceCall", args, block, trace)
			if traceErr != nil && c.logger != nil {
				c.logger.Debug("evmkit revert trace unavailable")
			}
		}

		err = rev
	}

	return result, err
}

func callArgs(msg Call) map[string]any {
	args := map[string]any{"from": msg.From, "to": msg.To}
	if len(msg.Data) > 0 {
		args["input"] = hexutil.Bytes(msg.Data)
	}

	if msg.Value != nil {
		args["value"] = (*hexutil.Big)(msg.Value)
	}

	if msg.Gas != 0 {
		args["gas"] = hexutil.Uint64(msg.Gas)
	}

	if msg.GasPrice != nil {
		args["gasPrice"] = (*hexutil.Big)(msg.GasPrice)
	}

	if msg.GasFeeCap != nil {
		args["maxFeePerGas"] = (*hexutil.Big)(msg.GasFeeCap)
	}

	if msg.GasTipCap != nil {
		args["maxPriorityFeePerGas"] = (*hexutil.Big)(msg.GasTipCap)
	}

	if msg.AccessList != nil {
		args["accessList"] = msg.AccessList
	}

	if msg.BlobGasFeeCap != nil {
		args["maxFeePerBlobGas"] = (*hexutil.Big)(msg.BlobGasFeeCap)
	}

	if len(msg.BlobHashes) > 0 {
		args["blobVersionedHashes"] = msg.BlobHashes
	}

	if len(msg.AuthorizationList) > 0 {
		args["authorizationList"] = msg.AuthorizationList
	}

	return args
}

// RegisterRevert registers a typed decoder for a custom error selector.
func (c *Client) RegisterRevert(selector [4]byte, decode func([]byte) error) {
	if decode != nil {
		c.customErrors.Store(selector, decode)
	}
}

func (c *Client) decodeRevert(err error, simulated bool) *RevertError {
	rev := &RevertError{
		Simulated: simulated,
	}

	var rpcErr *RPCError
	if errors.As(err, &rpcErr) {
		var data string
		if json.Unmarshal(rpcErr.Data, &data) != nil {
			var nested struct {
				Data string
			}

			_ = json.Unmarshal(rpcErr.Data, &nested)
			data = nested.Data
		}

		rev.Data, _ = hexutil.Decode(data)
		if len(rev.Data) >= 4 {
			copy(rev.Selector[:], rev.Data[:4])

			rev.Reason, _ = abi.UnpackRevert(rev.Data)

			rev.Reason = safeRevertReason(rev.Reason)
			if decoder, ok := c.customErrors.Load(rev.Selector); ok {
				rev.Custom = decoder.(func([]byte) error)(rev.Data[4:])
				if rev.Custom != nil {
					rev.Reason = rev.Custom.Error()
				}
			}

			if rev.Reason == "" {
				rev.Reason = commonRevertReason(rev.Selector, rev.Data[4:])
			}
		}
	}

	return rev
}

// Transaction reads a signed transaction by hash.
func (c *Client) Transaction(ctx context.Context, hash common.Hash) (*TxInfo, error) {
	tx, pending, err := c.routedEth.TransactionByHash(ctx, hash)
	if err != nil {
		return nil, interopError(err)
	}

	return &TxInfo{
		tx,
		pending,
		hash,
	}, nil
}

// Receipt reads a transaction receipt.
func (c *Client) Receipt(ctx context.Context, hash common.Hash) (*types.Receipt, error) {
	return c.TransactionReceipt(ctx, hash)
}

func interopError(err error) error {
	if errors.Is(err, ethereum.NotFound) {
		return errors.Join(ErrNotFound, err)
	}

	var gethErr gethrpc.Error
	if errors.As(err, &gethErr) {
		return &RPCError{
			Code:     gethErr.ErrorCode(),
			Message:  gethErr.Error(),
			Method:   "go-ethereum RPC",
			Endpoint: "configured endpoint",
			cause: classify(&wireError{
				Code:    gethErr.ErrorCode(),
				Message: gethErr.Error(),
			}),
		}
	}

	return err
}

type bridge struct {
	c *Client
}

func (b bridge) RoundTrip(req *http.Request) (*http.Response, error) {
	var input struct {
		ID     json.RawMessage   `json:"id"`
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(req.Body).Decode(&input); err != nil {
		return nil, err
	}

	args := make([]any, len(input.Params))
	for i, v := range input.Params {
		args[i] = v
	}

	ctx := req.Context()

	if err := b.c.writeGuard(input.Method); err != nil {
		return nil, err
	}

	resp, err := b.c.request(ctx, &Request{
		Method: input.Method,
		Params: args,
		Header: make(http.Header),
	})

	resp, err = checkResponse(resp, err)
	if err == nil {
		err = resp.Err
	}

	if err != nil {
		var rpcErr *RPCError
		if !errors.As(err, &rpcErr) {
			return nil, err
		}

		code := rpcErr.Code
		if code == 0 {
			code = -32000
		}

		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": input.ID, "error": wireError{
			code,
			rpcErr.Message,
			rpcErr.Data,
		}})

		return bridged(raw), nil
	}

	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": input.ID, "result": resp.Result})
	if err != nil {
		return nil, err
	}

	return bridged(raw), nil
}

func bridged(raw []byte) *http.Response {
	return &http.Response{
		StatusCode: 200,
		Header: http.Header{
			"Content-Type": []string{"application/json"},
		},
		Body: io.NopCloser(bytes.NewReader(raw)),
	}
}

func isPendingUnsupported(err error) bool {
	var rpcErr *RPCError
	return errors.As(err, &rpcErr) && (rpcErr.Code == -32602 || rpcErr.Code == -32601 || strings.Contains(strings.ToLower(rpcErr.Message), "pending"))
}
