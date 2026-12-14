package evmkit_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto/kzg4844"
	"github.com/holiman/uint256"
)

func TestTypedSetCodeTransaction(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	authority := c.WithSigner(chain.Account("alice"))
	relayer := c.WithSigner(chain.Account("bob"))
	delegate := chain.Account("carol").Address()

	auth, err := authority.SignSetCodeAuthorization(t.Context(), delegate, 0)
	if err != nil {
		t.Fatal(err)
	}

	signer, err := auth.Authority()
	if err != nil || signer != authority.Address() || auth.ChainID.Uint64() != c.ChainID() {
		t.Fatalf("authority = %s, %v", signer, err)
	}

	tx := types.NewTx(&types.SetCodeTx{
		ChainID:   uint256.NewInt(c.ChainID()),
		Nonce:     0,
		GasTipCap: uint256.NewInt(1_000_000_000),
		GasFeeCap: uint256.NewInt(3_000_000_000),
		Gas:       80_000,
		To:        authority.Address(),
		AuthList:  []types.SetCodeAuthorization{auth},
	})

	pending := relayer.SendTyped(t.Context(), tx)
	if err := pending.Err(); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt.Type != types.SetCodeTxType {
		t.Fatalf("set-code receipt = %+v, %v", receipt, err)
	}

	code, err := c.Code(t.Context(), authority.Address())
	if delegateFromCode, ok := types.ParseDelegation(code); err != nil || !ok || delegateFromCode != delegate {
		t.Fatalf("delegation = %x, %v", code, err)
	}

	blob := types.NewTx(&types.BlobTx{
		ChainID:    uint256.NewInt(c.ChainID()),
		Nonce:      1,
		Gas:        21_000,
		To:         common.HexToAddress("0x0123"),
		BlobFeeCap: uint256.NewInt(1),
	})
	if err := relayer.SendTyped(t.Context(), blob).Err(); err == nil || errors.Is(err, evmkit.ErrWrongChain) {
		t.Fatalf("missing sidecar error = %v", err)
	}
}

func TestTypedBlobTransaction(t *testing.T) {
	chain := evmtest.New(t)
	c := chain.Client()
	wallet := c.WithSigner(chain.Account("alice"))

	var blob kzg4844.Blob

	commitment, err := kzg4844.BlobToCommitment(&blob)
	if err != nil {
		t.Fatal(err)
	}

	proofs, err := kzg4844.ComputeCellProofs(&blob)
	if err != nil {
		t.Fatal(err)
	}

	sidecar := types.NewBlobTxSidecar(types.BlobSidecarVersion1, []kzg4844.Blob{blob}, []kzg4844.Commitment{commitment}, proofs)

	pending := wallet.Send(t.Context(), evmkit.Tx{
		To:          chain.Account("bob").Address(),
		BlobSidecar: sidecar,
	}, evmkit.Key("publish-blob"))
	if err := pending.Err(); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt.Type != types.BlobTxType || receipt.BlobGasUsed == 0 {
		t.Fatalf("blob receipt = %+v, %v", receipt, err)
	}
}

type legacyParitySigner struct {
	evmkit.Signer
}

func (s legacyParitySigner) SignHash(ctx context.Context, digest common.Hash) ([]byte, error) {
	signature, err := s.Signer.SignHash(ctx, digest)
	if err != nil {
		return nil, err
	}

	signature[64] += 27

	return signature, nil
}

func TestSendAllocatesSetCodeNonceAndChecksAuthorization(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()
	wallet := client.WithSigner(legacyParitySigner{
		Signer: chain.Account("alice"),
	})
	delegate := chain.Account("bob").Address()

	auth, err := wallet.SignPendingSetCodeAuthorization(t.Context(), delegate, true)
	if err != nil || auth.Nonce != 1 || auth.V > 1 {
		t.Fatalf("authorization = %+v, %v", auth, err)
	}

	stale, err := wallet.SignSetCodeAuthorization(t.Context(), delegate, 0)
	if err != nil {
		t.Fatal(err)
	}

	tx := evmkit.Tx{
		To:                wallet.Address(),
		AuthorizationList: []types.SetCodeAuthorization{stale},
	}
	if err := wallet.Send(t.Context(), tx).Err(); !errors.Is(err, evmkit.ErrNonceMismatch) {
		t.Fatalf("stale authorization returned %v", err)
	}

	tx.AuthorizationList[0] = auth

	pending := wallet.Send(t.Context(), tx, evmkit.Key("delegate"))
	if err := pending.Err(); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt.Type != types.SetCodeTxType {
		t.Fatalf("set-code receipt = %v, %v", receipt, err)
	}

	code, err := client.Code(t.Context(), wallet.Address())
	if address, ok := types.ParseDelegation(code); err != nil || !ok || address != delegate {
		t.Fatalf("delegation = %x, %v", code, err)
	}

	next := wallet.Send(t.Context(), evmkit.Tx{
		To: delegate,
	})
	if err := next.Err(); err != nil || next.Nonce() != 2 {
		t.Fatalf("follow-up nonce = %d, %v", next.Nonce(), err)
	}
}
