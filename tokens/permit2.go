package tokens

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

const permit2ABI = `[
{"type":"function","name":"DOMAIN_SEPARATOR","stateMutability":"view","inputs":[],"outputs":[{"type":"bytes32"}]},
{"type":"function","name":"allowance","stateMutability":"view","inputs":[{"type":"address"},{"type":"address"},{"type":"address"}],"outputs":[{"name":"amount","type":"uint160"},{"name":"expiration","type":"uint48"},{"name":"nonce","type":"uint48"}]},
{"type":"function","name":"permit","inputs":[{"name":"owner","type":"address"},{"name":"permitSingle","type":"tuple","components":[{"name":"details","type":"tuple","components":[{"name":"token","type":"address"},{"name":"amount","type":"uint160"},{"name":"expiration","type":"uint48"},{"name":"nonce","type":"uint48"}]},{"name":"spender","type":"address"},{"name":"sigDeadline","type":"uint256"}]},{"name":"signature","type":"bytes"}],"outputs":[]}
]`

// Permit2Writer works with Permit2 AllowanceTransfer on the configured network.
type Permit2Writer struct {
	contract *contract.Contract
	wallet   *evmkit.Wallet
}

// Permit2 binds the chain preset’s AllowanceTransfer contract. Supply an
// explicit address for a custom deployment or a chain without a known preset.
func Permit2(wallet *evmkit.Wallet, addresses ...common.Address) *Permit2Writer {
	address := common.HexToAddress(wallet.Client().Chain().Permit2)
	if len(addresses) > 0 {
		address = addresses[0]
	}

	return &Permit2Writer{
		contract: contract.MustFromABI(wallet.Client(), address, permit2ABI),
		wallet:   wallet,
	}
}

// Permit2Allowance is the signed PermitSingle payload used by AllowanceTransfer.
type Permit2Allowance struct {
	Details     Permit2Details
	Spender     common.Address
	SigDeadline *big.Int
}

// Permit2Details contains the token, allowance, expiry, and nonce.
type Permit2Details struct {
	Token      common.Address
	Amount     *big.Int
	Expiration *big.Int
	Nonce      *big.Int
}

type permit2StoredAllowance struct {
	Amount     *big.Int
	Expiration *big.Int
	Nonce      *big.Int
}

// SignPermit signs a PermitSingle approval using the stored allowance nonce.
// Expiration and deadline are Unix timestamps in seconds.
func (w *Permit2Writer) SignPermit(ctx context.Context, token, spender common.Address, amount *big.Int, expiration uint64, deadline *big.Int) (Permit2Allowance, []byte, error) {
	var permit Permit2Allowance

	if w.contract.Address() == (common.Address{}) {
		return permit, nil, fmt.Errorf("%w: Permit2 requires a deployment address on this chain", evmkit.ErrInvalidAddress)
	}

	owner := w.wallet.Address()
	if owner == (common.Address{}) {
		return permit, nil, evmkit.ErrNoSigner
	}

	if err := checkAmount(amount); err != nil {
		return permit, nil, err
	}

	if amount.BitLen() > 160 || expiration >= 1<<48 {
		return permit, nil, errors.New("tokens: Permit2 amount or expiration exceeds its ABI width")
	}

	if err := checkAmount(deadline); err != nil {
		return permit, nil, err
	}

	stored, err := contract.Call[permit2StoredAllowance](ctx, w.contract, "allowance", owner, token, spender)
	if err != nil {
		return permit, nil, err
	}

	domain, err := contract.Call[[32]byte](ctx, w.contract, "DOMAIN_SEPARATOR")
	if err != nil {
		return permit, nil, err
	}

	permit = Permit2Allowance{
		Details: Permit2Details{
			Token:      token,
			Amount:     new(big.Int).Set(amount),
			Expiration: new(big.Int).SetUint64(expiration),
			Nonce:      stored.Nonce,
		},
		Spender:     spender,
		SigDeadline: new(big.Int).Set(deadline),
	}
	data := apitypes.TypedData{
		Domain: apitypes.TypedDataDomain{
			VerifyingContract: w.contract.Address().Hex(),
		},
		PrimaryType: "PermitSingle",
		Types: apitypes.Types{
			"PermitDetails": {
				{
					Name: "token",
					Type: "address",
				},
				{
					Name: "amount",
					Type: "uint160",
				},
				{
					Name: "expiration",
					Type: "uint48",
				},
				{
					Name: "nonce",
					Type: "uint48",
				},
			},
			"PermitSingle": {
				{
					Name: "details",
					Type: "PermitDetails",
				},
				{
					Name: "spender",
					Type: "address",
				},
				{
					Name: "sigDeadline",
					Type: "uint256",
				},
			},
		},
		Message: apitypes.TypedDataMessage{
			"details": map[string]any{
				"token":      permit.Details.Token.Hex(),
				"amount":     permit.Details.Amount,
				"expiration": permit.Details.Expiration,
				"nonce":      permit.Details.Nonce,
			},
			"spender":     permit.Spender.Hex(),
			"sigDeadline": permit.SigDeadline,
		},
	}

	sig, err := signPermitDigest(ctx, w.wallet, data, domain)

	return permit, sig, err
}

// Permit submits a signed PermitSingle approval. The sender can relay a
// signature from a different owner.
func (w *Permit2Writer) Permit(ctx context.Context, owner common.Address, permit Permit2Allowance, signature []byte, opts ...evmkit.TxOption) *evmkit.Pending {
	if w.contract.Address() == (common.Address{}) {
		return evmkit.Failed(fmt.Errorf("%w: Permit2 requires a deployment address on this chain", evmkit.ErrInvalidAddress))
	}

	for _, n := range []*big.Int{permit.Details.Amount, permit.Details.Expiration, permit.Details.Nonce, permit.SigDeadline} {
		if err := checkAmount(n); err != nil {
			return evmkit.Failed(err)
		}
	}

	if permit.Details.Amount.BitLen() > 160 || permit.Details.Expiration.BitLen() > 48 || permit.Details.Nonce.BitLen() > 48 {
		return evmkit.Failed(errors.New("tokens: Permit2 fields exceed their ABI widths"))
	}

	return w.contract.Method("permit", owner, permit, signature).Send(ctx, w.wallet, opts...)
}
