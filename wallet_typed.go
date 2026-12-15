package evmkit

import (
	"context"
	"fmt"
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
		return types.SetCodeAuthorization{}, ErrInvalidTypedTx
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
		return types.SetCodeAuthorization{}, ErrInvalidAuthorization
	}

	auth.V = sig[64]
	if auth.V == 27 || auth.V == 28 {
		auth.V -= 27
	}

	auth.R.SetBytes(sig[:32])
	auth.S.SetBytes(sig[32:64])

	authority, err := auth.Authority()
	if err != nil || authority != w.Address() {
		return types.SetCodeAuthorization{}, ErrInvalidAuthorization
	}

	return auth, nil
}

// SignPendingSetCodeAuthorization reads the pending authority nonce. Set
// selfPaid when the authority also sends the outer transaction. Serialize that
// send with other transactions from the authority.
func (w *Wallet) SignPendingSetCodeAuthorization(ctx context.Context, delegate common.Address, selfPaid bool) (types.SetCodeAuthorization, error) {
	if w.signer == nil {
		return types.SetCodeAuthorization{}, ErrNoSigner
	}

	nonce, err := w.c.Nonce(ctx, w.Address())
	if err != nil {
		return types.SetCodeAuthorization{}, err
	}

	if selfPaid {
		if nonce == math.MaxUint64 {
			return types.SetCodeAuthorization{}, ErrInvalidTypedTx
		}

		nonce++
	}

	return w.SignSetCodeAuthorization(ctx, delegate, nonce)
}

// SendTyped sends a prepared EIP-7702 or EIP-4844 transaction through the wallet
// pipeline. Its nonce must match the wallet's next available nonce.
func (w *Wallet) SendTyped(ctx context.Context, tx *types.Transaction, opts ...TxOption) (*Pending, error) {
	if w.c.cfg.Mode != "live" {
		return nil, ErrReadOnly
	}

	if tx == nil || tx.Type() != types.SetCodeTxType && tx.Type() != types.BlobTxType {
		return nil, ErrInvalidTypedTx
	}

	if tx.ChainId().Cmp(new(big.Int).SetUint64(w.c.ChainID())) != 0 {
		return nil, ErrWrongChain
	}

	msg := Tx{
		To:                *tx.To(),
		Value:             tx.Value(),
		Data:              tx.Data(),
		Gas:               tx.Gas(),
		AccessList:        tx.AccessList(),
		MaxFee:            tx.GasFeeCap(),
		MaxPriorityFee:    tx.GasTipCap(),
		AuthorizationList: tx.SetCodeAuthorizations(),
		BlobSidecar:       tx.BlobTxSidecar(),
		MaxFeePerBlobGas:  tx.BlobGasFeeCap(),
	}
	if tx.Type() == types.BlobTxType {
		if _, err := encodeBlobSidecar(tx); err != nil {
			return nil, err
		}
	} else if len(msg.AuthorizationList) == 0 {
		return nil, ErrMissingAuthorizations
	}

	o := options(opts)

	nonce := tx.Nonce()
	if o.nonce != nil && *o.nonce != nonce {
		return nil, ErrNonceMismatch
	}

	o.nonce = nil
	o.matchNonce = &nonce

	return submission(w.submit(ctx, msg, false, true, o))
}

func (w *Wallet) validateAuthorizations(auths []types.SetCodeAuthorization, nonce uint64) error {
	selfNonce := nonce + 1

	for i := range auths {
		auth := &auths[i]

		authority, err := auth.Authority()
		if err != nil || auth.Nonce == math.MaxUint64 || !auth.ChainID.IsZero() && (!auth.ChainID.IsUint64() || auth.ChainID.Uint64() != w.c.ChainID()) {
			return fmt.Errorf("%w: index %d", ErrInvalidAuthorization, i)
		}

		if authority == w.Address() {
			if auth.Nonce != selfNonce {
				return fmt.Errorf("%w: authorization %d has nonce %d, expected %d", ErrNonceMismatch, i, auth.Nonce, selfNonce)
			}

			selfNonce++
		}
	}

	return nil
}

func encodeBlobSidecar(tx *types.Transaction) ([]byte, error) {
	sidecar := tx.BlobTxSidecar()
	if err := validateBlobSidecar(sidecar); err != nil {
		return nil, err
	}

	if err := sidecar.ValidateBlobCommitmentHashes(tx.BlobHashes()); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidBlobSidecar, err)
	}

	return rlp.EncodeToBytes(sidecar)
}

func validateBlobSidecar(sidecar *types.BlobTxSidecar) error {
	if sidecar == nil || len(sidecar.Blobs) == 0 || len(sidecar.Blobs) != len(sidecar.Commitments) {
		return ErrInvalidBlobSidecar
	}

	proofs := len(sidecar.Blobs)
	switch sidecar.Version {
	case types.BlobSidecarVersion0:
	case types.BlobSidecarVersion1:
		proofs *= kzg4844.CellProofsPerBlob
	default:
		return ErrInvalidBlobSidecar
	}

	if len(sidecar.Proofs) != proofs {
		return ErrInvalidBlobSidecar
	}

	return nil
}
