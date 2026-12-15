package tokens

import (
	"context"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
)

const erc721ABI = `[
"function balanceOf(address owner) view returns (uint256)",
"function ownerOf(uint256 id) view returns (address)",
"function tokenURI(uint256 id) view returns (string)",
"function getApproved(uint256 id) view returns (address)",
"function isApprovedForAll(address owner,address operator) view returns (bool)",
"function approve(address to,uint256 id)",
"function transferFrom(address from,address to,uint256 id)",
"function safeTransferFrom(address from,address to,uint256 id,bytes data)",
"function setApprovalForAll(address operator,bool approved)"
]`

// ERC721Reader exposes ERC-721 ownership and metadata.
type ERC721Reader struct {
	c *contract.Contract
}

// NewERC721 binds an ERC-721 contract.
func NewERC721(c *evmkit.Client, a common.Address) *ERC721Reader {
	return &ERC721Reader{
		contract.MustFromABI(c, a, erc721ABI),
	}
}

// BalanceOf reads the number of tokens an owner holds.
func (r *ERC721Reader) BalanceOf(ctx context.Context, a common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.c, "balanceOf", a)
}

// AddBalanceOf queues a BalanceOf read in the batch.
func (r *ERC721Reader) AddBalanceOf(batch *evmkit.Multi, a common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.c, "balanceOf", a)
}

// OwnerOf reads a token's owner.
func (r *ERC721Reader) OwnerOf(ctx context.Context, id *big.Int) (common.Address, error) {
	if err := checkAmount(id); err != nil {
		return common.Address{}, err
	}

	return contract.Call[common.Address](ctx, r.c, "ownerOf", id)
}

// AddOwnerOf queues a OwnerOf read in the batch.
func (r *ERC721Reader) AddOwnerOf(batch *evmkit.Multi, id *big.Int) evmkit.MultiValue[common.Address] {
	if err := checkAmount(id); err != nil {
		return evmkit.RejectedMultiValue[common.Address](err)
	}

	return contract.AddCall[common.Address](batch, r.c, "ownerOf", id)
}

// TokenURI reads a token's metadata URI.
func (r *ERC721Reader) TokenURI(ctx context.Context, id *big.Int) (string, error) {
	if err := checkAmount(id); err != nil {
		return "", err
	}

	return contract.Call[string](ctx, r.c, "tokenURI", id)
}

// AddTokenURI queues a TokenURI read in the batch.
func (r *ERC721Reader) AddTokenURI(batch *evmkit.Multi, id *big.Int) evmkit.MultiValue[string] {
	if err := checkAmount(id); err != nil {
		return evmkit.RejectedMultiValue[string](err)
	}

	return contract.AddCall[string](batch, r.c, "tokenURI", id)
}

// ERC721Writer enables ERC-721 transfers and approvals.
type ERC721Writer struct {
	*ERC721Reader
	wallet *evmkit.Wallet
}

// WithWallet enables ERC-721 writes.
func (r *ERC721Reader) WithWallet(w *evmkit.Wallet) *ERC721Writer {
	return &ERC721Writer{
		r,
		w,
	}
}

// SafeTransferFrom transfers a token and checks the receiving contract.
func (w *ERC721Writer) SafeTransferFrom(ctx context.Context, from, to common.Address, id *big.Int, data []byte, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(id); err != nil {
		return nil, err
	}

	return contract.Write(ctx, w.c, w.wallet, "safeTransferFrom", []any{from, to, id, data}, opts...)
}

// Approve authorizes a recipient to transfer a token.
func (w *ERC721Writer) Approve(ctx context.Context, to common.Address, id *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(id); err != nil {
		return nil, err
	}

	return contract.Write(ctx, w.c, w.wallet, "approve", []any{to, id}, opts...)
}

// SetApprovalForAll sets the operator approval flag.
func (w *ERC721Writer) SetApprovalForAll(ctx context.Context, operator common.Address, approved bool, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return contract.Write(ctx, w.c, w.wallet, "setApprovalForAll", []any{operator, approved}, opts...)
}
