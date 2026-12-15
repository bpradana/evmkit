// Package signer adapts external signing services to evmkit.
package signer

import (
	"context"
	"encoding/asn1"
	"errors"
	"io"
	"math/big"
	"os"

	"github.com/bpradana/evmkit"
	"github.com/ethereum/go-ethereum/accounts/keystore"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

// FromHex parses a secp256k1 private key. The key is omitted from errors.
func FromHex(key string) (evmkit.Signer, error) {
	return evmkit.PrivateKey(key)
}

const maxKeystoreSize = 4 << 20

// Keystore unlocks an Ethereum V3 JSON keystore file with its password.
func Keystore(path, password string) (evmkit.Signer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = f.Close()
	}()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}

	if info.Size() > maxKeystoreSize {
		return nil, errors.New("signer: keystore exceeds 4 MiB")
	}

	raw := make([]byte, info.Size())
	if _, err = io.ReadFull(f, raw); err != nil {
		return nil, err
	}

	key, err := keystore.DecryptKey(raw, password)
	if err != nil {
		return nil, errors.New("signer: could not decrypt keystore")
	}

	return evmkit.PrivateKey(hexutil.Encode(crypto.FromECDSA(key.PrivateKey)))
}

// DigestFunc sends exactly one Keccak digest to a remote signing service.
// It returns a 65-byte recoverable signature or an ASN.1 DER ECDSA signature.
type DigestFunc func(context.Context, common.Hash) ([]byte, error)

type remote struct {
	address common.Address
	sign    DigestFunc
}

// Remote adapts a digest signing service. Use secp256k1 and the prehashed API
// when wiring cloud KMS. The signature must recover to address.
func Remote(address common.Address, sign DigestFunc) evmkit.Signer {
	return &remote{
		address,
		sign,
	}
}

func (r *remote) Address() common.Address {
	return r.address
}
func (r *remote) SignTx(ctx context.Context, tx *types.Transaction, chain *big.Int) (*types.Transaction, error) {
	scheme := types.LatestSignerForChainID(chain)

	sig, err := r.SignHash(ctx, scheme.Hash(tx))
	if err != nil {
		return nil, err
	}

	return tx.WithSignature(scheme, sig)
}
func (r *remote) SignHash(ctx context.Context, hash common.Hash) ([]byte, error) {
	if r.sign == nil {
		return nil, errors.New("signer: missing digest signing function")
	}

	raw, err := r.sign(ctx, hash)
	if err != nil {
		return nil, err
	}

	var signature [65]byte

	curve := crypto.S256().Params().N

	var x, y *big.Int
	if len(raw) == 65 && raw[64] <= 28 {
		x, y = new(big.Int).SetBytes(raw[:32]), new(big.Int).SetBytes(raw[32:64])
	} else {
		var der struct {
			R *big.Int
			S *big.Int
		}

		extra, err := asn1.Unmarshal(raw, &der)
		if err != nil || len(extra) != 0 {
			return nil, errors.New("signer: invalid ECDSA signature")
		}

		x, y = der.R, der.S
	}

	if x == nil || y == nil || x.Sign() <= 0 || y.Sign() <= 0 || x.Cmp(curve) >= 0 || y.Cmp(curve) >= 0 {
		return nil, errors.New("signer: ECDSA values out of range")
	}

	if y.Cmp(new(big.Int).Rsh(curve, 1)) > 0 {
		y.Sub(curve, y)
	}

	x.FillBytes(signature[:32])
	y.FillBytes(signature[32:64])

	for i := range byte(2) {
		signature[64] = i

		key, err := crypto.SigToPub(hash[:], signature[:])
		if err == nil && crypto.PubkeyToAddress(*key) == r.address {
			return signature[:], nil
		}
	}

	return nil, errors.New("signer: signature does not recover to configured address")
}
