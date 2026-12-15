package tokens

import (
	"context"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
)

const erc6909ABI = `[
	"function balanceOf(address owner, uint256 id) view returns (uint256)",
	"function allowance(address owner, address spender, uint256 id) view returns (uint256)",
	"function isOperator(address owner, address spender) view returns (bool)",
	"function transfer(address receiver, uint256 id, uint256 amount) returns (bool)",
	"function transferFrom(address sender, address receiver, uint256 id, uint256 amount) returns (bool)",
	"function approve(address spender, uint256 id, uint256 amount) returns (bool)",
	"function setOperator(address spender, bool approved) returns (bool)"
]`

// ERC6909Reader exposes balances and permissions for ERC-6909 tokens.
type ERC6909Reader struct {
	c *contract.Contract
}

// NewERC6909 binds an ERC-6909 multi-token contract.
func NewERC6909(c *evmkit.Client, address common.Address) *ERC6909Reader {
	return &ERC6909Reader{
		c: contract.MustFromABI(c, address, erc6909ABI),
	}
}

// Address returns the multi-token contract address.
func (r *ERC6909Reader) Address() common.Address {
	return r.c.Address()
}

// BalanceOf reads an owner's raw balance for a token ID.
func (r *ERC6909Reader) BalanceOf(ctx context.Context, owner common.Address, id *big.Int) (*big.Int, error) {
	if err := checkAmount(id); err != nil {
		return nil, err
	}

	return contract.Call[*big.Int](ctx, r.c, "balanceOf", owner, id)
}

// AddBalanceOf queues a BalanceOf read in the batch.
func (r *ERC6909Reader) AddBalanceOf(batch *evmkit.Multi, owner common.Address, id *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(id); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.c, "balanceOf", owner, id)
}

// Allowance reads a spender's remaining allowance for a token ID.
func (r *ERC6909Reader) Allowance(ctx context.Context, owner, spender common.Address, id *big.Int) (*big.Int, error) {
	if err := checkAmount(id); err != nil {
		return nil, err
	}

	return contract.Call[*big.Int](ctx, r.c, "allowance", owner, spender, id)
}

// AddAllowance queues a Allowance read in the batch.
func (r *ERC6909Reader) AddAllowance(batch *evmkit.Multi, owner, spender common.Address, id *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(id); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.c, "allowance", owner, spender, id)
}

// IsOperator reports whether the spender can manage all of the owner's token IDs.
func (r *ERC6909Reader) IsOperator(ctx context.Context, owner, spender common.Address) (bool, error) {
	return contract.Call[bool](ctx, r.c, "isOperator", owner, spender)
}

// AddIsOperator queues a IsOperator read in the batch.
func (r *ERC6909Reader) AddIsOperator(batch *evmkit.Multi, owner, spender common.Address) evmkit.MultiValue[bool] {
	return contract.AddCall[bool](batch, r.c, "isOperator", owner, spender)
}

// ERC6909Writer enables ERC-6909 transfers and approvals.
type ERC6909Writer struct {
	*ERC6909Reader
	wallet *evmkit.Wallet
}

// WithWallet enables ERC-6909 writes.
func (r *ERC6909Reader) WithWallet(w *evmkit.Wallet) *ERC6909Writer {
	return &ERC6909Writer{
		ERC6909Reader: r,
		wallet:        w,
	}
}

// Transfer sends units of a token ID from the signer to the receiver.
func (w *ERC6909Writer) Transfer(ctx context.Context, receiver common.Address, id, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.writeAmount(ctx, "transfer", id, amount, []any{receiver, id, amount}, opts)
}

// TransferFrom sends units using the signer's per-ID allowance or operator permission.
func (w *ERC6909Writer) TransferFrom(ctx context.Context, sender, receiver common.Address, id, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.writeAmount(ctx, "transferFrom", id, amount, []any{sender, receiver, id, amount}, opts)
}

// Approve sets the allowance for a spender and a single token ID.
func (w *ERC6909Writer) Approve(ctx context.Context, spender common.Address, id, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.writeAmount(ctx, "approve", id, amount, []any{spender, id, amount}, opts)
}

// SetOperator sets the spender's permission to manage all of the signer's token IDs.
func (w *ERC6909Writer) SetOperator(ctx context.Context, spender common.Address, approved bool, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return contract.Write(ctx, w.c, w.wallet, "setOperator", []any{spender, approved}, opts...)
}

func (w *ERC6909Writer) writeAmount(ctx context.Context, method string, id, amount *big.Int, args []any, opts []evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(id); err != nil {
		return nil, err
	}

	if err := checkAmount(amount); err != nil {
		return nil, err
	}

	return contract.Write(ctx, w.c, w.wallet, method, args, opts...)
}
