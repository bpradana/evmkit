package signer

import (
	"context"
	"encoding/asn1"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/keystore"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestRemoteRecoversDERAndSignsTransaction(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}

	address := crypto.PubkeyToAddress(key.PublicKey)
	callback := func(_ context.Context, digest common.Hash) ([]byte, error) {
		sig, err := crypto.Sign(digest[:], key)
		if err != nil {
			return nil, err
		}

		r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:64])
		s.Sub(crypto.S256().Params().N, s)

		return asn1.Marshal(struct {
			R *big.Int
			S *big.Int
		}{
			r,
			s,
		})
	}
	remote := Remote(address, callback)
	chain := big.NewInt(1)
	unsigned := types.NewTx(&types.LegacyTx{
		To:       &address,
		Gas:      21000,
		GasPrice: big.NewInt(1),
	})

	signed, err := remote.SignTx(t.Context(), unsigned, chain)
	if err != nil {
		t.Fatal(err)
	}

	got, err := types.Sender(types.LatestSignerForChainID(chain), signed)
	if got != address || err != nil {
		t.Fatalf("sender = %s, %v", got, err)
	}

	wrong := Remote(common.Address{}, callback)
	if _, err := wrong.SignHash(t.Context(), common.Hash{}); err == nil {
		t.Fatal("incorrect signer address accepted")
	}

	invalid := Remote(address, func(context.Context, common.Hash) ([]byte, error) {
		return []byte{1}, nil
	})
	if _, err := invalid.SignHash(t.Context(), common.Hash{}); err == nil {
		t.Fatal("invalid signature accepted")
	}
}

func TestKeystoreUnlock(t *testing.T) {
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}

	a := crypto.PubkeyToAddress(key.PublicKey)

	data, err := keystore.EncryptKey(&keystore.Key{
		Address:    a,
		PrivateKey: key,
	}, "fixture", keystore.LightScryptN, keystore.LightScryptP)
	if err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(t.TempDir(), "keystore.json")
	if err = os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}

	loaded, err := Keystore(file, "fixture")
	if err != nil || loaded.Address() != a {
		t.Fatalf("keystore = %v, %v", loaded, err)
	}

	if _, err := Keystore(file, "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
}
