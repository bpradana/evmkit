package tokens

import (
	"context"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
)

const wrappedNativeABI = `[
	"function deposit() payable",
	"function withdraw(uint256 amount)"
]`

// WrappedNativeReader exposes ERC-20 reads for a WETH9-compatible contract.
type WrappedNativeReader struct {
	*ERC20Reader
	wrapper *contract.Contract
}

// NewWrappedNative binds a WETH9-compatible contract at an explicit address.
func NewWrappedNative(c *evmkit.Client, address common.Address) *WrappedNativeReader {
	return &WrappedNativeReader{
		ERC20Reader: NewERC20(c, address),
		wrapper:     contract.MustFromABI(c, address, wrappedNativeABI),
	}
}

// WrappedNativeWriter enables ERC-20 writes and native currency wrapping.
type WrappedNativeWriter struct {
	*ERC20Writer
	wrapper *contract.Contract
}

// WithWallet enables wrapping, unwrapping, and ERC-20 writes.
func (r *WrappedNativeReader) WithWallet(w *evmkit.Wallet) *WrappedNativeWriter {
	return &WrappedNativeWriter{
		ERC20Writer: r.ERC20Reader.WithWallet(w),
		wrapper:     r.wrapper,
	}
}

// Deposit wraps the given native amount, in the chain's smallest unit, for the signer.
func (w *WrappedNativeWriter) Deposit(ctx context.Context, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(amount); err != nil {
		return nil, err
	}

	return contract.WriteValue(ctx, w.wrapper, w.wallet, amount, "deposit", nil, opts...)
}

// Withdraw burns the signer's wrapped units and returns the native currency to the signer.
func (w *WrappedNativeWriter) Withdraw(ctx context.Context, amount *big.Int, opts ...evmkit.TxOption) (*evmkit.Pending, error) {
	if err := checkAmount(amount); err != nil {
		return nil, err
	}

	return contract.Write(ctx, w.wrapper, w.wallet, "withdraw", []any{amount}, opts...)
}
