package userop_test

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit/evmtest"
	"github.com/bpradana/evmkit/userop"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestHashVersionsAndSimpleAccountSignature(t *testing.T) {
	chain := evmtest.New(t)
	wallet := chain.Client().WithSigner(chain.Account("alice"))
	op := userop.Operation{
		Sender:               common.HexToAddress("0x4321"),
		Nonce:                (*hexutil.Big)(big.NewInt(7)),
		CallData:             []byte{1, 2, 3},
		CallGasLimit:         21_000,
		VerificationGasLimit: 45_000,
		PreVerificationGas:   30_000,
		MaxFeePerGas:         (*hexutil.Big)(big.NewInt(2_000_000_000)),
		MaxPriorityFeePerGas: (*hexutil.Big)(big.NewInt(1_000_000_000)),
	}
	config := userop.HashConfig{
		Version:    userop.V07,
		ChainID:    chain.Client().ChainID(),
		EntryPoint: common.HexToAddress("0x0000000071727De22E5E9d8BAf0edAc6f37da032"),
	}

	hash, err := userop.Hash(op, config)
	if err != nil {
		t.Fatal(err)
	}

	accountGas := new(big.Int).Lsh(big.NewInt(45_000), 128)
	accountGas.Or(accountGas, big.NewInt(21_000))

	fees := new(big.Int).Lsh(big.NewInt(1_000_000_000), 128)
	fees.Or(fees, big.NewInt(2_000_000_000))

	packed := crypto.Keccak256(
		common.LeftPadBytes(op.Sender.Bytes(), 32),
		common.LeftPadBytes([]byte{7}, 32),
		crypto.Keccak256(nil),
		crypto.Keccak256([]byte{1, 2, 3}),
		accountGas.FillBytes(make([]byte, 32)),
		big.NewInt(30_000).FillBytes(make([]byte, 32)),
		fees.FillBytes(make([]byte, 32)),
		crypto.Keccak256(nil),
	)

	want := crypto.Keccak256Hash(packed, common.LeftPadBytes(config.EntryPoint.Bytes(), 32), new(big.Int).SetUint64(config.ChainID).FillBytes(make([]byte, 32)))
	if hash != want {
		t.Fatalf("v0.7 hash = %s, want %s", hash, want)
	}

	signed, err := userop.SignSimpleAccount(t.Context(), wallet, op, config)
	if err != nil || len(signed.Signature) != 65 {
		t.Fatalf("signature = %x, %v", signed.Signature, err)
	}

	signature := bytes.Clone(signed.Signature)
	signature[64] -= 27

	publicKey, err := crypto.SigToPub(accounts.TextHash(hash.Bytes()), signature)
	if err != nil || crypto.PubkeyToAddress(*publicKey) != wallet.Address() {
		t.Fatalf("signature recovery = %v", err)
	}

	config.Version = userop.V08

	domainHash, err := userop.Hash(signed, config)
	if err != nil || domainHash == hash {
		t.Fatalf("v0.8 hash = %s, %v", domainHash, err)
	}

	config.ChainID++

	other, err := userop.Hash(signed, config)
	if err != nil || other == domainHash {
		t.Fatalf("v0.8 hash on another chain = %s, %v", other, err)
	}
}
