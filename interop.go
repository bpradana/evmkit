package evmkit

import (
	"context"
	"math/big"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

var (
	_ bind.ContractBackend = (*Client)(nil)
	_ bind.DeployBackend   = (*Client)(nil)
)

// CodeAt implements the go-ethereum contract caller.
func (c *Client) CodeAt(ctx context.Context, a common.Address, n *big.Int) ([]byte, error) {
	block := "latest"
	if n != nil {
		block = hexutil.EncodeBig(n)
	}

	var code hexutil.Bytes

	err := c.RPC().CallContext(ctx, &code, "eth_getCode", a, block)

	return code, err
}

// CallContract executes a go-ethereum call at a block number or latest.
func (c *Client) CallContract(ctx context.Context, msg ethereum.CallMsg, n *big.Int) ([]byte, error) {
	if n == nil {
		return c.Call(ctx, msg)
	}

	return c.Call(ctx, msg, BlockRef(hexutil.EncodeBig(n)))
}

// PendingCodeAt returns contract code in pending state.
func (c *Client) PendingCodeAt(ctx context.Context, a common.Address) ([]byte, error) {
	var code hexutil.Bytes

	err := c.RPC().CallContext(ctx, &code, "eth_getCode", a, "pending")

	return code, err
}

// PendingNonceAt implements go-ethereum nonce lookup.
func (c *Client) PendingNonceAt(ctx context.Context, a common.Address) (uint64, error) {
	var nonce hexutil.Uint64

	err := c.RPC().CallContext(ctx, &nonce, "eth_getTransactionCount", a, "pending")

	return uint64(nonce), err
}

// SuggestGasPrice returns the node's legacy gas price.
func (c *Client) SuggestGasPrice(ctx context.Context) (*big.Int, error) {
	var fee hexutil.Big

	err := c.RPC().CallContext(ctx, &fee, "eth_gasPrice")

	return (*big.Int)(&fee), err
}

// SuggestGasTipCap returns the node's suggested priority fee.
func (c *Client) SuggestGasTipCap(ctx context.Context) (*big.Int, error) {
	var fee hexutil.Big

	err := c.RPC().CallContext(ctx, &fee, "eth_maxPriorityFeePerGas")

	return (*big.Int)(&fee), err
}

// HeaderByNumber reads the header at a block number or latest.
func (c *Client) HeaderByNumber(ctx context.Context, n *big.Int) (*types.Header, error) {
	return c.header(ctx, n)
}

func (c *Client) header(ctx context.Context, n *big.Int) (*types.Header, error) {
	header, err := c.routedEth.HeaderByNumber(ctx, n)
	return header, interopError(err)
}

// EstimateGas estimates gas for a call message.
func (c *Client) EstimateGas(ctx context.Context, msg ethereum.CallMsg) (uint64, error) {
	var gas hexutil.Uint64

	err := c.RPC().CallContext(ctx, &gas, "eth_estimateGas", callArgs(msg))
	if errorsIsRevert(err) {
		err = c.decodeRevert(err, true)
	}

	return uint64(gas), err
}

// SendTransaction journals and broadcasts a pre-signed transaction.
func (c *Client) SendTransaction(ctx context.Context, tx *types.Transaction) error {
	if c.cfg.Mode != "live" {
		return ErrReadOnly
	}

	if tx == nil {
		return ErrMissingRecipient
	}

	from, err := types.Sender(types.LatestSignerForChainID(new(big.Int).SetUint64(c.ChainID())), tx)
	if err != nil {
		return err
	}

	_, err = submission((&Wallet{
		c: c,
	}).sendRaw(ctx, tx, from))

	return err
}

// FilterLogs queries Ethereum logs using the supplied bounds and topics.
func (c *Client) FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error) {
	logs, err := c.routedEth.FilterLogs(ctx, q)
	return logs, interopError(err)
}

// TransactionReceipt reads a receipt and preserves ethereum.NotFound for bindings.
func (c *Client) TransactionReceipt(ctx context.Context, h common.Hash) (*types.Receipt, error) {
	receipt, err := c.routedEth.TransactionReceipt(ctx, h)
	return receipt, interopError(err)
}

// TransactOpts adapts a wallet signer to go-ethereum bindings.
// Set Context before calling a binding. Wallet.Send provides the full wallet policy.
func TransactOpts(w *Wallet) *bind.TransactOpts {
	opts := &bind.TransactOpts{
		From: w.Address(),
	}
	opts.Signer = func(addr common.Address, tx *types.Transaction) (*types.Transaction, error) {
		if addr != w.Address() {
			return nil, bind.ErrNotAuthorized
		}

		if w.c.cfg.Mode != "live" {
			return nil, ErrReadOnly
		}

		ctx := opts.Context
		if ctx == nil {
			ctx = context.Background()
		}

		return w.signTx(ctx, tx)
	}

	return opts
}

// TransactionByHash reads a transaction and its pending status for bindings.
func (c *Client) TransactionByHash(ctx context.Context, h common.Hash) (*types.Transaction, bool, error) {
	tx, pending, err := c.routedEth.TransactionByHash(ctx, h)
	return tx, pending, interopError(err)
}
