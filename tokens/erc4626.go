package tokens

import (
	"context"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
)

const erc4626ABI = `[
	"function asset() view returns (address)",
	"function totalAssets() view returns (uint256)",
	"function convertToShares(uint256 assets) view returns (uint256)",
	"function convertToAssets(uint256 shares) view returns (uint256)",
	"function maxDeposit(address receiver) view returns (uint256)",
	"function maxMint(address receiver) view returns (uint256)",
	"function maxWithdraw(address owner) view returns (uint256)",
	"function maxRedeem(address owner) view returns (uint256)",
	"function previewDeposit(uint256 assets) view returns (uint256)",
	"function previewMint(uint256 shares) view returns (uint256)",
	"function previewWithdraw(uint256 assets) view returns (uint256)",
	"function previewRedeem(uint256 shares) view returns (uint256)",
	"function deposit(uint256 assets, address receiver) returns (uint256)",
	"function mint(uint256 shares, address receiver) returns (uint256)",
	"function withdraw(uint256 assets, address receiver, address owner) returns (uint256)",
	"function redeem(uint256 shares, address receiver, address owner) returns (uint256)"
]`

// ERC4626Reader exposes vault reads and ERC-20 reads for the vault shares.
type ERC4626Reader struct {
	*ERC20Reader
	vault *contract.Contract
}

// NewERC4626 binds a tokenized vault at the given address.
func NewERC4626(c *evmkit.Client, address common.Address) *ERC4626Reader {
	return &ERC4626Reader{
		ERC20Reader: NewERC20(c, address),
		vault:       contract.MustFromABI(c, address, erc4626ABI),
	}
}

// Asset returns the underlying ERC-20 token address.
func (r *ERC4626Reader) Asset(ctx context.Context) (common.Address, error) {
	return contract.Call[common.Address](ctx, r.vault, "asset")
}

// AddAsset queues a Asset read in the batch.
func (r *ERC4626Reader) AddAsset(batch *evmkit.Multi) evmkit.MultiValue[common.Address] {
	return contract.AddCall[common.Address](batch, r.vault, "asset")
}

// TotalAssets returns the raw underlying assets managed by the vault.
func (r *ERC4626Reader) TotalAssets(ctx context.Context) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.vault, "totalAssets")
}

// AddTotalAssets queues a TotalAssets read in the batch.
func (r *ERC4626Reader) AddTotalAssets(batch *evmkit.Multi) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.vault, "totalAssets")
}

// ConvertToShares estimates shares for the given raw assets, excluding fees.
func (r *ERC4626Reader) ConvertToShares(ctx context.Context, assets *big.Int) (*big.Int, error) {
	return r.quote(ctx, "convertToShares", assets)
}

// AddConvertToShares queues a ConvertToShares read in the batch.
func (r *ERC4626Reader) AddConvertToShares(batch *evmkit.Multi, assets *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(assets); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.vault, "convertToShares", assets)
}

// ConvertToAssets estimates raw assets for the given shares, excluding fees.
func (r *ERC4626Reader) ConvertToAssets(ctx context.Context, shares *big.Int) (*big.Int, error) {
	return r.quote(ctx, "convertToAssets", shares)
}

// AddConvertToAssets queues a ConvertToAssets read in the batch.
func (r *ERC4626Reader) AddConvertToAssets(batch *evmkit.Multi, shares *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(shares); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.vault, "convertToAssets", shares)
}

// MaxDeposit returns the maximum raw assets the receiver may deposit.
func (r *ERC4626Reader) MaxDeposit(ctx context.Context, receiver common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.vault, "maxDeposit", receiver)
}

// AddMaxDeposit queues a MaxDeposit read in the batch.
func (r *ERC4626Reader) AddMaxDeposit(batch *evmkit.Multi, receiver common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.vault, "maxDeposit", receiver)
}

// MaxMint returns the maximum raw shares the receiver may mint.
func (r *ERC4626Reader) MaxMint(ctx context.Context, receiver common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.vault, "maxMint", receiver)
}

// AddMaxMint queues a MaxMint read in the batch.
func (r *ERC4626Reader) AddMaxMint(batch *evmkit.Multi, receiver common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.vault, "maxMint", receiver)
}

// MaxWithdraw returns the maximum raw assets that can be withdrawn for the owner.
func (r *ERC4626Reader) MaxWithdraw(ctx context.Context, owner common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.vault, "maxWithdraw", owner)
}

// AddMaxWithdraw queues a MaxWithdraw read in the batch.
func (r *ERC4626Reader) AddMaxWithdraw(batch *evmkit.Multi, owner common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.vault, "maxWithdraw", owner)
}

// MaxRedeem returns the maximum raw shares that can be redeemed for the owner.
func (r *ERC4626Reader) MaxRedeem(ctx context.Context, owner common.Address) (*big.Int, error) {
	return contract.Call[*big.Int](ctx, r.vault, "maxRedeem", owner)
}

// AddMaxRedeem queues a MaxRedeem read in the batch.
func (r *ERC4626Reader) AddMaxRedeem(batch *evmkit.Multi, owner common.Address) evmkit.MultiValue[*big.Int] {
	return contract.AddCall[*big.Int](batch, r.vault, "maxRedeem", owner)
}

// PreviewDeposit estimates the raw shares received for the given assets, including fees.
func (r *ERC4626Reader) PreviewDeposit(ctx context.Context, assets *big.Int) (*big.Int, error) {
	return r.quote(ctx, "previewDeposit", assets)
}

// AddPreviewDeposit queues a PreviewDeposit read in the batch.
func (r *ERC4626Reader) AddPreviewDeposit(batch *evmkit.Multi, assets *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(assets); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.vault, "previewDeposit", assets)
}

// PreviewMint estimates the raw assets required to mint the given shares, including fees.
func (r *ERC4626Reader) PreviewMint(ctx context.Context, shares *big.Int) (*big.Int, error) {
	return r.quote(ctx, "previewMint", shares)
}

// AddPreviewMint queues a PreviewMint read in the batch.
func (r *ERC4626Reader) AddPreviewMint(batch *evmkit.Multi, shares *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(shares); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.vault, "previewMint", shares)
}

// PreviewWithdraw estimates the raw shares required to withdraw the given assets, including fees.
func (r *ERC4626Reader) PreviewWithdraw(ctx context.Context, assets *big.Int) (*big.Int, error) {
	return r.quote(ctx, "previewWithdraw", assets)
}

// AddPreviewWithdraw queues a PreviewWithdraw read in the batch.
func (r *ERC4626Reader) AddPreviewWithdraw(batch *evmkit.Multi, assets *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(assets); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.vault, "previewWithdraw", assets)
}

// PreviewRedeem estimates the raw assets returned for the given shares, including fees.
func (r *ERC4626Reader) PreviewRedeem(ctx context.Context, shares *big.Int) (*big.Int, error) {
	return r.quote(ctx, "previewRedeem", shares)
}

// AddPreviewRedeem queues a PreviewRedeem read in the batch.
func (r *ERC4626Reader) AddPreviewRedeem(batch *evmkit.Multi, shares *big.Int) evmkit.MultiValue[*big.Int] {
	if err := checkAmount(shares); err != nil {
		return evmkit.RejectedMultiValue[*big.Int](err)
	}

	return contract.AddCall[*big.Int](batch, r.vault, "previewRedeem", shares)
}

func (r *ERC4626Reader) quote(ctx context.Context, method string, amount *big.Int) (*big.Int, error) {
	if err := checkAmount(amount); err != nil {
		return nil, err
	}

	return contract.Call[*big.Int](ctx, r.vault, method, amount)
}

// ERC4626Writer enables vault operations with a wallet.
type ERC4626Writer struct {
	*ERC4626Reader
	wallet *evmkit.Wallet
}

// WithWallet enables ERC-4626 vault writes.
func (r *ERC4626Reader) WithWallet(w *evmkit.Wallet) *ERC4626Writer {
	return &ERC4626Writer{
		ERC4626Reader: r,
		wallet:        w,
	}
}

// Shares returns an ERC-20 writer for transferring or approving vault shares.
func (w *ERC4626Writer) Shares() *ERC20Writer {
	return w.ERC20Reader.WithWallet(w.wallet)
}

// Deposit transfers raw underlying assets from the signer and mints shares to the receiver.
func (w *ERC4626Writer) Deposit(ctx context.Context, assets *big.Int, receiver common.Address, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.writeAmount(ctx, "deposit", assets, []any{assets, receiver}, opts)
}

// Mint mints an exact quantity of raw shares to the receiver using the signer's assets.
func (w *ERC4626Writer) Mint(ctx context.Context, shares *big.Int, receiver common.Address, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.writeAmount(ctx, "mint", shares, []any{shares, receiver}, opts)
}

// Withdraw burns the owner's shares to send an exact quantity of raw assets to the receiver.
func (w *ERC4626Writer) Withdraw(ctx context.Context, assets *big.Int, receiver, owner common.Address, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.writeAmount(ctx, "withdraw", assets, []any{assets, receiver, owner}, opts)
}

// Redeem burns an exact quantity of the owner's raw shares and sends assets to the receiver.
func (w *ERC4626Writer) Redeem(ctx context.Context, shares *big.Int, receiver, owner common.Address, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	return w.writeAmount(ctx, "redeem", shares, []any{shares, receiver, owner}, opts)
}

func (w *ERC4626Writer) writeAmount(ctx context.Context, method string, amount *big.Int, args []any, opts []evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(amount); err != nil {
		return nil, err
	}

	return contract.Write(ctx, w.vault, w.wallet, method, args, opts...)
}
