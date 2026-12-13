package evmkit

import (
	"context"
	"encoding/hex"
	"errors"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

func TestPrivateKeyFromEnvAndRecoverableSignatures(t *testing.T) {
	generated, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}

	token := hex.EncodeToString(crypto.FromECDSA(generated))
	t.Setenv("EVMKIT_TEST_KEY", token)

	key, err := PrivateKeyFromEnv("EVMKIT_TEST_KEY")
	if err != nil {
		t.Fatal(err)
	}

	if _, ok := os.LookupEnv("EVMKIT_TEST_KEY"); ok {
		t.Fatal("environment key was not cleared")
	}

	if key.Address() != crypto.PubkeyToAddress(generated.PublicKey) {
		t.Fatalf("signer address = %s", key.Address())
	}

	if _, err := PrivateKey("sensitive-invalid-value"); err == nil || strings.Contains(err.Error(), "sensitive-invalid-value") {
		t.Fatalf("key parse error = %v", err)
	}

	c := clientFor(t, func(context.Context, string, wireRequest) (any, error) {
		return nil, errors.New("unexpected RPC")
	})
	w := c.WithSigner(key)
	message := []byte("evmkit fixture")

	signature, err := w.SignMessage(t.Context(), message)
	if err != nil {
		t.Fatal(err)
	}

	pub, err := crypto.SigToPub(accounts.TextHash(message), signature)
	if err != nil || crypto.PubkeyToAddress(*pub) != w.Address() {
		t.Fatalf("message recovery = %v, %v", pub, err)
	}

	a := common.HexToAddress("0x1")
	unsigned := types.NewTx(&types.LegacyTx{
		Nonce:    1,
		To:       &a,
		Gas:      21000,
		GasPrice: big.NewInt(1),
	})

	signed, err := w.signTx(t.Context(), unsigned)
	if err != nil || signed.ChainId().Uint64() != 1337 {
		t.Fatalf("signed = %v, %v", signed, err)
	}
}

func TestSignMessagePolicyAndTypedDataValidation(t *testing.T) {
	c := clientFor(t, func(context.Context, string, wireRequest) (any, error) {
		return nil, errors.New("unexpected RPC")
	}, WithReadOnly())

	w := c.WithSigner(nil)
	if _, err := w.SignMessage(t.Context(), nil); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("read-only error = %v", err)
	}

	if _, err := w.SignTypedData(t.Context(), apitypes.TypedData{}); err == nil {
		t.Fatal("invalid typed data accepted")
	}
}
