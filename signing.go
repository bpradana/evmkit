package evmkit

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"
	"os"
	"strings"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

// Signer signs chain-bound transactions and 32-byte digests.
type Signer interface {
	Address() common.Address
	SignTx(context.Context, *types.Transaction, *big.Int) (*types.Transaction, error)
	SignHash(context.Context, common.Hash) ([]byte, error)
}

type privateKey struct {
	key *ecdsa.PrivateKey
}

func (k *privateKey) String() string {
	return k.Address().Hex()
}
func (k *privateKey) GoString() string {
	return k.String()
}
func (k *privateKey) Address() common.Address {
	return crypto.PubkeyToAddress(k.key.PublicKey)
}
func (k *privateKey) SignTx(ctx context.Context, tx *types.Transaction, chain *big.Int) (*types.Transaction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return types.SignTx(tx, types.LatestSignerForChainID(chain), k.key)
}
func (k *privateKey) SignHash(ctx context.Context, hash common.Hash) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return crypto.Sign(hash[:], k.key)
}

// PrivateKey parses a secp256k1 private key without including key material in errors.
func PrivateKey(hex string) (Signer, error) {
	key, err := crypto.HexToECDSA(strings.TrimPrefix(hex, "0x"))
	if err != nil {
		return nil, fmt.Errorf("%w: expected a valid 32-byte hexadecimal private key", ErrInvalidPrivateKey)
	}

	return &privateKey{
		key,
	}, nil
}

// PrivateKeyFromEnv reads and unsets a private-key environment variable.
func PrivateKeyFromEnv(name string) (Signer, error) {
	value, ok := os.LookupEnv(name)
	if !ok {
		return nil, fmt.Errorf("%w: private key environment variable is unset", ErrInvalidPrivateKey)
	}

	if err := os.Unsetenv(name); err != nil {
		return nil, fmt.Errorf("%w: could not clear private key environment variable", ErrInvalidPrivateKey)
	}

	return PrivateKey(value)
}

// SignMessage signs an EIP-191 personal message.
func (w *Wallet) SignMessage(ctx context.Context, msg []byte) ([]byte, error) {
	return w.signHash(ctx, common.BytesToHash(accounts.TextHash(msg)))
}

// SignTypedData signs EIP-712 structured data.
func (w *Wallet) SignTypedData(ctx context.Context, data apitypes.TypedData) ([]byte, error) {
	hash, _, err := apitypes.TypedDataAndHash(data)
	if err != nil {
		return nil, err
	}

	return w.signHash(ctx, common.BytesToHash(hash))
}

// SignDigest signs an already-computed digest without adding a message prefix.
func (w *Wallet) SignDigest(ctx context.Context, digest common.Hash) ([]byte, error) {
	return w.signHash(ctx, digest)
}

func (w *Wallet) signHash(ctx context.Context, hash common.Hash) ([]byte, error) {
	if w.c.cfg.Mode == "read_only" {
		return nil, ErrReadOnly
	}

	if w.signer == nil {
		return nil, ErrNoSigner
	}

	ctx, done, err := w.c.activity(ctx)
	if err != nil {
		return nil, err
	}
	defer done()

	return w.signer.SignHash(ctx, hash)
}

func (w *Wallet) signTx(ctx context.Context, tx *types.Transaction) (*types.Transaction, error) {
	chain := new(big.Int).SetUint64(w.c.ChainID())
	scheme := types.LatestSignerForChainID(chain)
	payload := scheme.Hash(tx)
	txType := tx.Type()

	var sidecar []byte

	if txType == types.BlobTxType {
		var err error

		sidecar, err = encodeBlobSidecar(tx)
		if err != nil {
			return nil, err
		}
	}

	signed, err := w.signer.SignTx(ctx, tx, new(big.Int).Set(chain))
	if err != nil {
		return nil, err
	}

	if signed == nil || signed.ChainId().Cmp(chain) != 0 || signed.Type() != txType || scheme.Hash(signed) != payload {
		return nil, ErrSignerChangedTransaction
	}

	if sidecar != nil {
		got, err := encodeBlobSidecar(signed)
		if err != nil || !bytes.Equal(got, sidecar) {
			return nil, ErrInvalidBlobSidecar
		}
	}

	from, err := types.Sender(scheme, signed)
	if err != nil || from != w.Address() {
		return nil, fmt.Errorf("%w: signed transaction sender does not match wallet", ErrSignerMismatch)
	}

	return signed, nil
}
