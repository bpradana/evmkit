package evmkit_test

import (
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
	tx := types.NewTx(&types.BlobTx{
		ChainID:    uint256.NewInt(c.ChainID()),
		GasTipCap:  uint256.NewInt(1_000_000_000),
		GasFeeCap:  uint256.NewInt(3_000_000_000),
		Gas:        21_000,
		To:         chain.Account("bob").Address(),
		BlobFeeCap: uint256.NewInt(3_000_000_000),
		BlobHashes: sidecar.BlobHashes(),
		Sidecar:    sidecar,
	})

	pending := wallet.SendTyped(t.Context(), tx)
	if err := pending.Err(); err != nil {
		t.Fatal(err)
	}

	chain.Mine(1)

	receipt, err := pending.Wait(t.Context())
	if err != nil || receipt.Type != types.BlobTxType || receipt.BlobGasUsed == 0 {
		t.Fatalf("blob receipt = %+v, %v", receipt, err)
	}
}
