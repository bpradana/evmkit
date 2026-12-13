package tokens

import (
	"context"
	"errors"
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

const erc1155ABI = `[
"function balanceOf(address owner,uint256 id) view returns (uint256)",
"function balanceOfBatch(address[] owners,uint256[] ids) view returns (uint256[])",
"function uri(uint256 id) view returns (string)",
"function isApprovedForAll(address owner,address operator) view returns (bool)",
"function setApprovalForAll(address operator,bool approved)",
"function safeTransferFrom(address from,address to,uint256 id,uint256 amount,bytes data)",
"function safeBatchTransferFrom(address from,address to,uint256[] ids,uint256[] amounts,bytes data)"
]`

// ERC721Reader exposes ERC-721 ownership and metadata.
type ERC721Reader struct {
	c *contract.Contract
}

// ERC721 binds an ERC-721 contract.
func ERC721(c *evmkit.Client, a common.Address) *ERC721Reader {
	return &ERC721Reader{
		contract.MustFromABI(c, a, erc721ABI),
	}
}

// BalanceOf reads the number of tokens an owner holds.
func (r *ERC721Reader) BalanceOf(ctx context.Context, a common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.c, "balanceOf", a)
}

// OwnerOf reads a token's owner.
func (r *ERC721Reader) OwnerOf(ctx context.Context, id *big.Int) (common.Address, error) {
	if err := checkAmount(id); err != nil {
		return common.Address{}, err
	}

	return contract.Call[common.Address](ctx, r.c, "ownerOf", id)
}

// TokenURI reads a token's metadata URI.
func (r *ERC721Reader) TokenURI(ctx context.Context, id *big.Int) (string, error) {
	if err := checkAmount(id); err != nil {
		return "", err
	}

	return contract.Call[string](ctx, r.c, "tokenURI", id)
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
func (w *ERC721Writer) SafeTransferFrom(ctx context.Context, from, to common.Address, id *big.Int, data []byte, opts ...evmkit.TxOption) *evmkit.Pending {
	if err := checkAmount(id); err != nil {
		return evmkit.Failed(err)
	}

	return contract.Write(ctx, w.c, w.wallet, "safeTransferFrom", []any{from, to, id, data}, opts...)
}

// Approve authorizes a recipient to transfer a token.
func (w *ERC721Writer) Approve(ctx context.Context, to common.Address, id *big.Int, opts ...evmkit.TxOption) *evmkit.Pending {
	if err := checkAmount(id); err != nil {
		return evmkit.Failed(err)
	}

	return contract.Write(ctx, w.c, w.wallet, "approve", []any{to, id}, opts...)
}

// SetApprovalForAll sets the operator approval flag.
func (w *ERC721Writer) SetApprovalForAll(ctx context.Context, operator common.Address, approved bool, opts ...evmkit.TxOption) *evmkit.Pending {
	return contract.Write(ctx, w.c, w.wallet, "setApprovalForAll", []any{operator, approved}, opts...)
}

// ERC1155Reader exposes ERC-1155 token balances and metadata.
type ERC1155Reader struct {
	c *contract.Contract
}

// ERC1155 binds an ERC-1155 contract.
func ERC1155(c *evmkit.Client, a common.Address) *ERC1155Reader {
	return &ERC1155Reader{
		contract.MustFromABI(c, a, erc1155ABI),
	}
}

// BalanceOf reads one owner's balance for a token ID.
func (r *ERC1155Reader) BalanceOf(ctx context.Context, a common.Address, id *big.Int) (*big.Int, error) {
	if err := checkAmount(id); err != nil {
		return nil, err
	}

	return contract.Call[*big.Int](ctx, r.c, "balanceOf", a, id)
}

// BalanceOfBatch reads balances for corresponding address and token ID pairs.
func (r *ERC1155Reader) BalanceOfBatch(ctx context.Context, a []common.Address, ids []*big.Int) ([]*big.Int, error) {
	if len(a) != len(ids) {
		return nil, errors.New("tokens: owners and IDs must have the same length")
	}

	for _, id := range ids {
		if err := checkAmount(id); err != nil {
			return nil, err
		}
	}

	return contract.Call[[]*big.Int](ctx, r.c, "balanceOfBatch", a, ids)
}

// URI reads the metadata URI for a token ID.
func (r *ERC1155Reader) URI(ctx context.Context, id *big.Int) (string, error) {
	if err := checkAmount(id); err != nil {
		return "", err
	}

	return contract.Call[string](ctx, r.c, "uri", id)
}

// ERC1155Writer enables ERC-1155 transfers and approvals.
type ERC1155Writer struct {
	*ERC1155Reader
	wallet *evmkit.Wallet
}

// WithWallet enables ERC-1155 writes.
func (r *ERC1155Reader) WithWallet(w *evmkit.Wallet) *ERC1155Writer {
	return &ERC1155Writer{
		r,
		w,
	}
}

// SafeTransferFrom transfers one token ID.
func (w *ERC1155Writer) SafeTransferFrom(ctx context.Context, from, to common.Address, id, amount *big.Int, data []byte, opts ...evmkit.TxOption) *evmkit.Pending {
	for _, n := range []*big.Int{id, amount} {
		if err := checkAmount(n); err != nil {
			return evmkit.Failed(err)
		}
	}

	return contract.Write(ctx, w.c, w.wallet, "safeTransferFrom", []any{from, to, id, amount, data}, opts...)
}

// SafeBatchTransferFrom transfers corresponding token IDs and amounts.
func (w *ERC1155Writer) SafeBatchTransferFrom(ctx context.Context, from, to common.Address, ids, amounts []*big.Int, data []byte, opts ...evmkit.TxOption) *evmkit.Pending {
	if len(ids) != len(amounts) {
		return evmkit.Failed(errors.New("tokens: IDs and amounts must have the same length"))
	}

	for i, id := range ids {
		if err := checkAmount(id); err != nil {
			return evmkit.Failed(err)
		}

		if err := checkAmount(amounts[i]); err != nil {
			return evmkit.Failed(err)
		}
	}

	return contract.Write(ctx, w.c, w.wallet, "safeBatchTransferFrom", []any{from, to, ids, amounts, data}, opts...)
}

// SetApprovalForAll sets the operator approval flag.
func (w *ERC1155Writer) SetApprovalForAll(ctx context.Context, operator common.Address, approved bool, opts ...evmkit.TxOption) *evmkit.Pending {
	return contract.Write(ctx, w.c, w.wallet, "setApprovalForAll", []any{operator, approved}, opts...)
}
