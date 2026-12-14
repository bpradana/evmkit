package evmkit

import (
	"bytes"
	"context"
	"errors"
	"math"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto/kzg4844"
	"github.com/ethereum/go-ethereum/rlp"
)

// SignSetCodeAuthorization signs a chain-bound EIP-7702 delegation or revocation
// using the supplied authority nonce. A zero delegate revokes the delegation.
func (w *Wallet) SignSetCodeAuthorization(ctx context.Context, delegate common.Address, nonce uint64) (types.SetCodeAuthorization, error) {
	if w.c.ChainID() == 0 || nonce == math.MaxUint64 {
		return types.SetCodeAuthorization{}, errors.New("evmkit: invalid set-code chain ID or nonce")
	}

	auth := types.SetCodeAuthorization{
		Address: delegate,
		Nonce:   nonce,
	}
	auth.ChainID.SetUint64(w.c.ChainID())

	sig, err := w.signHash(ctx, auth.SigHash())
	if err != nil {
		return types.SetCodeAuthorization{}, err
	}

	if len(sig) != 65 {
		return types.SetCodeAuthorization{}, errors.New("evmkit: invalid set-code signature length")
	}

	auth.V = sig[64]
	auth.R.SetBytes(sig[:32])
	auth.S.SetBytes(sig[32:64])

	authority, err := auth.Authority()
	if err != nil || authority != w.Address() {
		return types.SetCodeAuthorization{}, errors.New("evmkit: set-code signature does not match wallet")
	}

	return auth, nil
}

// SendTyped signs, journals, and broadcasts an EIP-7702 or EIP-4844 transaction.
// The caller supplies and coordinates the nonce, gas limit, and fees. Blob
// transactions require a complete sidecar prepared by the caller.
func (w *Wallet) SendTyped(ctx context.Context, tx *types.Transaction) *Pending {
	if w.c.cfg.Mode != "live" {
		return Failed(ErrReadOnly)
	}

	if w.signer == nil {
		return Failed(errors.New("evmkit: wallet has no signer"))
	}

	if tx == nil || tx.Type() != types.SetCodeTxType && tx.Type() != types.BlobTxType {
		return Failed(errors.New("evmkit: SendTyped requires a set-code or blob transaction"))
	}

	if tx.ChainId().Cmp(new(big.Int).SetUint64(w.c.ChainID())) != 0 {
		return Failed(ErrWrongChain)
	}

	if tx.Nonce() == math.MaxUint64 || tx.Gas() == 0 || tx.GasFeeCap().Cmp(tx.GasTipCap()) < 0 {
		return Failed(errors.New("evmkit: invalid typed transaction nonce, gas limit, or fees"))
	}

	if err := w.c.checkFeeCap(tx.GasFeeCap()); err != nil {
		return Failed(err)
	}

	var sidecar []byte

	if tx.Type() == types.BlobTxType {
		if err := w.c.checkFeeCap(tx.BlobGasFeeCap()); err != nil {
			return Failed(err)
		}

		var err error

		sidecar, err = encodeBlobSidecar(tx)
		if err != nil {
			return Failed(err)
		}
	} else if len(tx.SetCodeAuthorizations()) == 0 {
		return Failed(errors.New("evmkit: set-code transaction has no authorizations"))
	}

	ctx, done, err := w.c.activity(ctx)
	if err != nil {
		return Failed(err)
	}
	defer done()

	balance, err := w.c.Balance(ctx, w.Address())
	if err != nil {
		return Failed(err)
	}

	if balance.Cmp(tx.Cost()) < 0 {
		return Failed(ErrInsufficientFunds)
	}

	signed, err := w.signTx(ctx, tx)
	if err != nil {
		return Failed(err)
	}

	if sidecar != nil {
		got, err := encodeBlobSidecar(signed)
		if err != nil || !bytes.Equal(got, sidecar) {
			return Failed(errors.New("evmkit: signer changed the blob sidecar"))
		}
	}

	return w.SendRaw(ctx, signed)
}

func encodeBlobSidecar(tx *types.Transaction) ([]byte, error) {
	sidecar := tx.BlobTxSidecar()
	if sidecar == nil || len(sidecar.Blobs) == 0 || len(sidecar.Blobs) != len(sidecar.Commitments) {
		return nil, errors.New("evmkit: blob transaction requires a complete sidecar")
	}

	if err := sidecar.ValidateBlobCommitmentHashes(tx.BlobHashes()); err != nil {
		return nil, err
	}

	proofs := len(sidecar.Blobs)
	switch sidecar.Version {
	case types.BlobSidecarVersion0:
	case types.BlobSidecarVersion1:
		proofs *= kzg4844.CellProofsPerBlob
	default:
		return nil, errors.New("evmkit: unknown blob sidecar version")
	}

	if len(sidecar.Proofs) != proofs {
		return nil, errors.New("evmkit: blob sidecar has the wrong number of proofs")
	}

	return rlp.EncodeToBytes(sidecar)
}
