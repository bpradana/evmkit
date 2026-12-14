package tokens

import (
	"context"
	"errors"
	"math/big"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/contract"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

// PermitSignature holds a Solidity-compatible EIP-2612 signature.
type PermitSignature struct {
	V uint8
	R [32]byte
	S [32]byte
}

// SignPermit signs an EIP-2612 approval with the owner's wallet. It uses the
// token's current nonce and domain separator. It submits no transaction.
func (w *ERC20Writer) SignPermit(ctx context.Context, owner, spender common.Address, amount, deadline *big.Int) (PermitSignature, error) {
	if owner == (common.Address{}) || owner != w.wallet.Address() {
		return PermitSignature{}, errors.New("tokens: permit owner must be the wallet signer")
	}

	if err := checkAmount(amount); err != nil {
		return PermitSignature{}, err
	}

	if err := checkAmount(deadline); err != nil {
		return PermitSignature{}, err
	}

	nonce, err := contract.Call[*big.Int](ctx, w.c, "nonces", owner)
	if err != nil {
		return PermitSignature{}, err
	}

	domain, err := contract.Call[[32]byte](ctx, w.c, "DOMAIN_SEPARATOR")
	if err != nil {
		return PermitSignature{}, err
	}

	data := apitypes.TypedData{
		Domain: apitypes.TypedDataDomain{
			VerifyingContract: w.c.Address().Hex(),
		},
		PrimaryType: "Permit",
		Types: apitypes.Types{
			"Permit": {
				{
					Name: "owner",
					Type: "address",
				},
				{
					Name: "spender",
					Type: "address",
				},
				{
					Name: "value",
					Type: "uint256",
				},
				{
					Name: "nonce",
					Type: "uint256",
				},
				{
					Name: "deadline",
					Type: "uint256",
				},
			},
		},
		Message: apitypes.TypedDataMessage{
			"owner":    owner.Hex(),
			"spender":  spender.Hex(),
			"value":    amount,
			"nonce":    nonce,
			"deadline": deadline,
		},
	}

	sig, err := signPermitDigest(ctx, w.wallet, data, domain)
	if err != nil {
		return PermitSignature{}, err
	}

	var result PermitSignature

	copy(result.R[:], sig[:32])
	copy(result.S[:], sig[32:64])
	result.V = sig[64]

	return result, nil
}

// signPermitDigest combines the on-chain domain with the local EIP-712 struct.
func signPermitDigest(ctx context.Context, wallet *evmkit.Wallet, data apitypes.TypedData, domain [32]byte) ([]byte, error) {
	body, err := data.HashStruct(data.PrimaryType, data.Message)
	if err != nil {
		return nil, err
	}

	digest := crypto.Keccak256Hash([]byte{0x19, 0x01}, domain[:], body)

	signed, err := wallet.SignDigest(ctx, digest)
	if err != nil {
		return nil, err
	}

	if len(signed) != crypto.SignatureLength {
		return nil, errors.New("tokens: invalid permit signature length")
	}

	sig := append([]byte(nil), signed...)
	if sig[64] >= 27 {
		sig[64] -= 27
	}

	if !crypto.ValidateSignatureValues(sig[64], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:64]), true) {
		return nil, errors.New("tokens: invalid permit signature values")
	}

	pub, err := crypto.SigToPub(digest[:], sig)
	if err != nil || crypto.PubkeyToAddress(*pub) != wallet.Address() {
		return nil, errors.New("tokens: permit signature does not match owner")
	}

	sig[64] += 27

	return sig, nil
}
