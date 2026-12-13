package evmkit_test

import (
	"errors"
	"math/big"
	"testing"

	"github.com/bpradana/evmkit"
	"github.com/bpradana/evmkit/evmtest"
	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func TestBindingInteropAndNotFound(t *testing.T) {
	chain := evmtest.New(t)
	client := chain.Client()

	var (
		backend bind.ContractBackend = client
		deploy  bind.DeployBackend   = client
	)

	addr := chain.Account("alice").Address()
	if code, err := backend.CodeAt(t.Context(), addr, nil); err != nil || len(code) != 0 {
		t.Fatalf("CodeAt = %x, %v", code, err)
	}

	if nonce, err := backend.PendingNonceAt(t.Context(), addr); err != nil || nonce != 0 {
		t.Fatalf("PendingNonceAt = %d, %v", nonce, err)
	}

	if _, err := deploy.TransactionReceipt(t.Context(), common.Hash{}); !errors.Is(err, ethereum.NotFound) || !errors.Is(err, evmkit.ErrNotFound) {
		t.Fatalf("receipt error = %v", err)
	}

	w := client.WithSigner(chain.Account("alice"))
	opts := evmkit.TransactOpts(w)
	opts.Context = t.Context()

	tx := types.NewTx(&types.LegacyTx{
		GasPrice: big.NewInt(1),
		Gas:      21000,
		To:       &addr,
	})
	if _, err := opts.Signer(common.Address{}, tx); !errors.Is(err, bind.ErrNotAuthorized) {
		t.Fatalf("unexpected signer error %v", err)
	}

	if signed, err := opts.Signer(addr, tx); err != nil || signed.ChainId().Uint64() != 1337 {
		t.Fatalf("signed = %v, %v", signed, err)
	}
}

func TestInteropProtectsSafetyModes(t *testing.T) {
	chain := evmtest.New(t, evmkit.WithReadOnly())
	if err := chain.Client().SendTransaction(t.Context(), nil); !errors.Is(err, evmkit.ErrReadOnly) {
		t.Fatalf("send error = %v", err)
	}

	var hash common.Hash
	if err := chain.Client().Eth().Client().CallContext(t.Context(), &hash, "eth_sendRawTransaction", "0x"); !errors.Is(err, evmkit.ErrReadOnly) {
		t.Fatalf("Eth escaped safety mode: %v", err)
	}
}
